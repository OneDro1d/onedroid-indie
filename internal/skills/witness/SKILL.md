---
name: onedroid-witness
description: Act as the witness of a OneDroid claims block - decide, claim by claim, whether the evidence another agent pointed to shows its claim, and sign the decision with your own key. Use when asked to witness, review or check an agent's claims block, or to run `onedroid witness`.
---

# Witnessing a claims block (OneDroid Indie)

An agent that did the work wrote a claims block at the end of its turn: one claim per line, each with
evidence pointers. You are the witness: a second, independent reader. You decide for each claim whether
its evidence shows it. You never add evidence and never edit the block.

## Steps

1. See the block and where its pointers lead:
   `onedroid witness [session] --seq <N> --dir <the repository the work was done in>`
   (`onedroid claims` lists the turn ends and their sequence numbers.)
2. For each claim, open what each pointer names yourself:
   - `{"file","line"}`: read that line in the repository.
   - `{"command","output_sha256"}` or `{"test","output_sha256"}`: run it again as its own call, then get
     the sha256 of what it printed with `onedroid claims hash '<command>'`, the way the agent's hash was made.
     `<command> | sha256sum` counts the trailing newline that the record leaves out, so it differs even when
     the output is the same. A different hash is not a contradiction by itself: say what differed.
   - `{"record":"<session>#<sequence>"}`: `onedroid show <session>` and find that row.
3. Decide with the format's words, nothing else:
   - `EVIDENCED`: a pointer shows the claim. Name it in `on.proofs` (0-based).
   - `CONTRADICTED`: a pointer shows the opposite. Name it in `on.counter` (0-based, the same pointer
     list: Indie's block has one), never left empty; say what it shows in `note`.
   - `NO EVIDENCE PUBLISHED`: the pointers do not show it either way.
   - `EVIDENCE AVAILABLE ON REQUEST`, `WITHDRAWN`: only when the author says so.
   - `confidence`: `high`, or `low` when you are unsure; say why in `note`.
   - A claim the agent should have made and did not (a file it deleted, a test it skipped):
     `{"id":"M-001","verdict":"MISSING CLAIM","text":"...","note":"..."}`.
4. Write one JSON line per claim to a file, then record it under your own name and key:
   `onedroid witness --seq <N> --name <your-name> --model <your model> --method "<how you checked>" --decisions <file> --key <your SSH key> --identity <id>`

## Rules

- Your key must not be the working agent's key: the kit refuses this machine's pass-list key (VR-I11).
- Without `--key` the file is unsigned and shown as "a claim, not a decision". A person must hold the
  key you sign with: their name goes on the signature.
- A witness file is never replaced. A second opinion is a second witness under another name.
- Decide every claim the block lists; the kit refuses a file that skips one.
