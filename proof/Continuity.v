(* A ticket carries the expected instruction count and a slice budget.
   Counts are relative to one trusted starting checkpoint. *)
From Coq Require Import List PeanoNat.

Section Continuity.
Variable State : Type.
Variable step : State -> State.
Variables halted yields : State -> bool.

Fixpoint walk (n : nat) (x : State) : State :=
  match n with
  | 0 => x
  | S k => walk k (step x)
  end.

(* Count the YIELD instruction. A halted state takes no more steps. *)
Fixpoint slice (fuel : nat) (x : State) : nat * State :=
  match fuel with
  | 0 => (0, x)
  | S k =>
      if halted x then (0, x) else
      if yields x then (1, step x) else
      let r := slice k (step x) in (S (fst r), snd r)
  end.

Lemma slice_path n x : snd (slice n x) = walk (fst (slice n x)) x.
Proof.
  revert x. induction n as [|n IH]; intro x; [reflexivity|].
  cbn [slice]. destruct (halted x); [reflexivity|].
  destruct (yields x); [reflexivity|]. exact (IH (step x)).
Qed.

Lemma append_path n k x : walk (n + k) x = walk k (walk n x).
Proof.
  revert x. induction n as [|n IH]; intro x; [reflexivity|exact (IH (step x))].
Qed.

Definition checkpoint := (nat * State)%type.
Definition ticket := (nat * nat)%type.
Definition aligned (start : State) (c : checkpoint) := snd c = walk (fst c) start.

(* Failed attempts leave no commit. A zero budget models such a pause. *)
Definition submit (c : checkpoint) (t : ticket) : checkpoint :=
  if Nat.eqb (fst c) (fst t) then
    let r := slice (snd t) (snd c) in (fst c + fst r, snd r)
  else c.

Lemma slice_progress n k x : halted x = false ->
  n < fst (submit (n, x) (n, S k)).
Proof.
  intro H. unfold submit. cbn [fst snd]. rewrite Nat.eqb_refl.
  cbn [slice fst]. rewrite H. destruct (yields x); cbn [fst];
    rewrite Nat.add_succ_r; apply le_n_S; apply Nat.le_add_r.
Qed.

Lemma publish start c t : aligned start c ->
  aligned start (submit c t) /\ fst c <= fst (submit c t).
Proof.
  intro H. unfold submit. destruct (Nat.eqb (fst c) (fst t)).
  - split.
    + unfold aligned in *. cbn [fst snd].
      rewrite slice_path, append_path, <- H. reflexivity.
    + apply Nat.le_add_r.
  - split; [exact H|apply Nat.le_refl].
Qed.

Theorem continuity start c ts : aligned start c ->
  aligned start (fold_left submit ts c) /\ fst c <= fst (fold_left submit ts c).
Proof.
  revert c. induction ts as [|t ts IH]; intros c H.
  - split; [exact H|apply Nat.le_refl].
  - destruct (publish start c t H) as [V L].
    destruct (IH (submit c t) V) as [W M].
    split; [exact W|exact (Nat.le_trans _ _ _ L M)].
Qed.

Definition execute start ts := fold_left submit ts (0, start).

Corollary agreement start xs ys :
  fst (execute start xs) = fst (execute start ys) ->
  snd (execute start xs) = snd (execute start ys).
Proof.
  intro equal.
  assert (path : forall ts, snd (execute start ts) = walk (fst (execute start ts)) start).
  { intro ts. exact (proj1 (continuity start (0, start) ts eq_refl)). }
  rewrite (path xs), (path ys), equal. reflexivity.
Qed.

Lemma stale c t : fst t < fst c -> submit c t = c.
Proof.
  intro strict. unfold submit. destruct (Nat.eqb (fst c) (fst t)) eqn:E; [|reflexivity].
  apply Nat.eqb_eq in E. rewrite E in strict.
  exfalso. exact (Nat.lt_irrefl _ strict).
Qed.

Theorem stale_forever start c t ts : aligned start c -> fst t < fst c ->
  let later := fold_left submit ts c in submit later t = later.
Proof.
  intros H older later. apply stale.
  destruct (continuity start c ts H) as [_ L].
  exact (Nat.lt_le_trans _ _ _ older L).
Qed.

(* Already validated snapshots, one writer, atomic file replacements. *)
Definition disk := (checkpoint * option (checkpoint * checkpoint))%type.
Variable same : forall a b : checkpoint, {a = b} + {a <> b}.

Definition recover (d : disk) : option checkpoint :=
  match d with
  | (s, None) => Some s
  | (s, Some (a, b)) =>
      if same s a then Some b else if same s b then Some b else None
  end.

Inductive cut := BeforeJournal | AfterJournal | AfterExport.

Definition interrupted (d : disk) (a b : checkpoint) (p : cut) : disk :=
  match p with
  | BeforeJournal => d
  | AfterJournal => (a, Some (a, b))
  | AfterExport => (b, Some (a, b))
  end.

Lemma recover_cut d a b p : recover d = Some a ->
  recover (interrupted d a b p) =
  Some (match p with BeforeJournal => a | _ => b end).
Proof.
  intro H. destruct p; [exact H| |]; cbn [interrupted recover].
  - destruct (same a a); congruence.
  - destruct (same b a); [reflexivity|]. destruct (same b b); congruence.
Qed.

(* A retry after any cut has the same effect as one complete delivery. *)
Theorem redelivery d n x k p : halted x = false -> recover d = Some (n, x) ->
  let t := (n, S k) in
  let next := submit (n, x) t in
  option_map (fun c => submit c t) (recover (interrupted d (n, x) next p)) = Some next.
Proof.
  intros live ready t next. rewrite (recover_cut d (n, x) next p ready).
  assert (once : submit next t = next) by (apply stale; exact (slice_progress n k x live)).
  destruct p; [reflexivity| |]; exact (f_equal (@Some checkpoint) once).
Qed.
End Continuity.

Print Assumptions slice_progress.
Print Assumptions continuity.
Print Assumptions agreement.
Print Assumptions stale_forever.
Print Assumptions redelivery.
