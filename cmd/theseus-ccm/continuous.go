package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	ccm "github.com/freecomputation/theseus-ccm"
)

func inventory(path string) ccm.Inventory {
	return func() ([]ccm.Executor, error) {
		if path == "" {
			return []ccm.Executor{ccm.Local}, nil
		}
		f, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		data, e := io.ReadAll(io.LimitReader(f, 16385))
		if e != nil {
			return nil, e
		}
		if len(data) > 16384 {
			return nil, ccm.ErrInventory
		}
		var hosts []ccm.Executor
		for _, line := range strings.Split(string(data), "\n") {
			name := strings.TrimSpace(line)
			if name == "" || strings.HasPrefix(name, "#") {
				continue
			}
			if name == "local" {
				hosts = append(hosts, ccm.Local)
				continue
			}
			peer, e := ccm.SSH(name, 30*time.Second)
			if e != nil {
				return nil, e
			}
			hosts = append(hosts, peer)
		}
		return hosts, nil
	}
}

func continuous(dir string, budget uint64, path string) int {
	if budget == 0 || budget > ccm.MaxSlice {
		return 64
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, e := ccm.Run(ctx, dir, budget, inventory(path))
	if e == context.Canceled {
		return 10
	}
	if e != nil {
		return 1
	}
	return 0
}
