package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	ccm "github.com/freecomputation/theseus-ccm"
	"github.com/freecomputation/theseus-ccm/internal/quorum"
)

func inputFile(path string, limit int) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e == nil && len(b) > limit {
		e = quorum.ErrConfig
	}
	return b, e
}

func cluster(args []string) int {
	if len(args) < 2 || len(args) > 4 {
		return 64
	}
	data, e := inputFile(args[1], 16384)
	if e != nil {
		return 1
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg quorum.Config
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return 64
	}
	client, e := quorum.Open(cfg)
	if e != nil {
		return 64
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "seed":
		if len(args) < 3 {
			return 64
		}
		code, err := inputFile(args[2], ccm.MaxProgram)
		if err != nil {
			return 1
		}
		var state []byte
		if len(args) == 4 {
			state, err = inputFile(args[3], ccm.StateSize)
			if err != nil || len(state) != ccm.StateSize {
				return 1
			}
		}
		e = client.Seed(ctx, code, state)
	case "run":
		if len(args) > 3 {
			return 64
		}
		path := ""
		if len(args) == 3 {
			path = args[2]
			if path == "" {
				return 64
			}
		}
		e = client.Run(ctx, inventory(path))
	case "status", "snapshot":
		if len(args) != 2 {
			return 64
		}
		view, err := client.Read(ctx)
		if err != nil {
			return 1
		}
		raw := view.State.Snapshot()
		if args[0] == "snapshot" {
			_, e = os.Stdout.Write(raw[:])
		} else {
			e = json.NewEncoder(os.Stdout).Encode(map[string]any{
				"owner": view.Owner(), "owner_revision": view.OwnerRevision, "revision": view.Revision,
				"steps": view.State.Steps(), "halted": view.State.Halted(), "snapshot": hex.EncodeToString(raw[:])})
		}
	default:
		return 64
	}
	if ctx.Err() != nil {
		return 10
	}
	if errors.Is(e, quorum.ErrConflict) {
		return 12
	}
	if e != nil {
		return 1
	}
	return 0
}
