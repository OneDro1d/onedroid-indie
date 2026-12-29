# OneDroid Indie: twelve questions before you install it

OneDroid Indie records every Claude Code session on your machine and checks what your agent says it did against that
record. Before you install something that watches every session, you should be able to check each answer below yourself.

Every "Check it" link points at release **v0.6.1** (commit `62ff78a`): the claim in [PRODUCT.md](PRODUCT.md), with
the command that shows it, or a line of the README. A later release may move a line; the claim's letter and number stay.

| # | Question | Answer | Check it |
|---|---|---|---|
| 1 | What does it record, and who can read it? | Every Claude Code session, in a record on your machine that is signed as it is written and readable by your user only. | PRODUCT.md [P2](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1564), [line 5](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L5) |
| 2 | Does anything leave my machine? | No, not on its own, and there is no telemetry. A connection happens only when you run a command that makes one (the optional claim witness check, `onedroid audit`, a PR comment, an Enterprise plane), and `onedroid egress` lists the connections the kit opened. | PRODUCT.md [P1](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1527), README [line 197](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/README.md#L197) |
| 3 | How much of my prompts is kept? | Your choice: the first 200 characters (the default), all of it, or only a hash. Secrets are redacted in the default mode and in full mode. | PRODUCT.md [P2](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1577-L1585) (test `TestTextModeFullRedactsAtAnyPosition`); `onedroid text` |
| 4 | Can it see my keys? | A prompt carrying a key you registered is refused before the model sees it, and the key is never written to the record. Any other credential raises an alert; the call goes ahead unless you set `block --all on`. | PRODUCT.md [D1](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1201), [D2](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1334) |
| 5 | What does it change in Claude Code? | It adds 11 hooks to Claude Code's settings and keeps yours. The two hooks that can refuse a call are installed to fail closed. | PRODUCT.md [A0](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L57) |
| 6 | Can I remove it completely? | Yes. `onedroid uninstall --claude` removes exactly the hooks it added; `--purge` also deletes the record. | PRODUCT.md [P3](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1587) |
| 7 | Will it slow my sessions down? | Not shown: there is no published measurement of the time it adds to a turn. One slow part, the search for keys registered by an older version, is capped per hook (about 1.4 s in the worst case measured). | PRODUCT.md [lines 1264-1271](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1264-L1271) (the cap); a measurement per turn: not shown |
| 8 | How do I know the record wasn't changed? | `onedroid sessions verify` shows every byte of a session's record covered by one signed chain from the key of your Indie folder. So a change made without the key shows, except an end that was cut off. The key is a file your own account can read and replace, so it does not rule out a rewrite by a program that runs as you, your agent included; `onedroid sessions verify --key` with a key you noted down earlier shows a replaced one ([SIGNING.md](SIGNING.md)). It does not show that the agent told the truth. | PRODUCT.md [B7](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L566) |
| 9 | What does it check about my agent? | At every turn end it checks the agent's claims against the session record, marks each one, and sends a disproven or unproven claim back to the agent to fix. Since v0.6.33 `onedroid init --claude` has the agent asked for its claims; `--no-claims-ask` or `onedroid claims ask off` turns that off, except for a turn the claim witness will check, if you turned the witness on (`onedroid claims remote off` stops that too). | PRODUCT.md [B0](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L250), [B3](PRODUCT.md) (the default, as of this version) |
| 10 | Does it need an account, and what does it cost? | No account to install or run it, and free under Apache-2.0. The optional claim witness check needs a OneDroid account and a witness key, and uses its credits (a new account gets 1,000 credits once, at sign-up). | README [line 3](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/README.md#L3) (free), [Install](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/README.md#L17-L35) (no sign-in step), PRODUCT.md [B9](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.30/docs/PRODUCT.md#L1109-L1111) (experimental, 1,000 credits once), [witness setup page](https://docs.onedroid.ai/claim-witness-setup) (1,000 credits once) |
| 11 | Which systems does it run on? | Linux and macOS. Native Windows is not supported yet; on Windows, use WSL and the Linux build. | README [lines 22-23](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/README.md#L22-L23) |
| 12 | Can I read the code? | Yes: [github.com/OneDro1d/onedroid-indie](https://github.com/OneDro1d/onedroid-indie), Apache-2.0, and every claim in its spec carries the command that checks it, or is marked not yet shown with the reason. | README [line 362](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/README.md#L362), PRODUCT.md [lines 19-22](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L19-L22) |

## Who Indie is not for

- You don't use Claude Code. Indie hooks into Claude Code only.
- You need native Windows. Use WSL, or wait.
- You want a central server for a whole team today. The Enterprise plane is optional and not yet shown
  (PRODUCT.md [P4](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1608)).
- You want a security product. Indie alerts on credentials and can refuse your registered keys, but it doesn't stop
  every leak unless you set `block --all on`, and a credential in a tool result is only alerted on, because the command
  has already run (PRODUCT.md [D2](https://github.com/OneDro1d/onedroid-indie/blob/v0.6.1/docs/PRODUCT.md#L1334)).
- You need proof that your agent was right. Indie shows what the record shows against what the agent said; the
  judgement is still yours.
