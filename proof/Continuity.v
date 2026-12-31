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

Theorem stale_forever start c t ts : aligned start c -> fst t < fst c ->
  let later := fold_left submit ts c in submit later t = later.
Proof.
  intros H older later.
  destruct (continuity start c ts H) as [_ L].
  assert (strict : fst t < fst later) by exact (Nat.lt_le_trans _ _ _ older L).
  unfold submit. destruct (Nat.eqb (fst later) (fst t)) eqn:E; [|reflexivity].
  apply Nat.eqb_eq in E. rewrite E in strict.
  exfalso. exact (Nat.lt_irrefl _ strict).
Qed.
End Continuity.

Print Assumptions slice_progress.
Print Assumptions continuity.
Print Assumptions agreement.
Print Assumptions stale_forever.
