# Claims check a-fixture

Source: a page. Records: private (each record has a share link). The verdicts are the argus-claims run's; the statements and outcomes are the OneDroid claim witness's. The links below are the witness's. A private record's share link is a secret: whoever has it reads the record until it expires. Do not publish this report unless the records are public.

The claims are ranked by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one.

no questions given: ranked by importance to a reader

## Pages

| page | match.text | statement | link |
|---|---|---|---|
| https://example.com/ | SUPPORTED | the saved copy matches the live page | https://evidence.example/r/fbc8ef8c162f68f9e9755e645c96628d0ca946e68bcd7e1d42f47972b2b36966?token=SHARETOKEN0123456789 |
| https://example.com/pricing | SUPPORTED | the saved copy matches the live page | https://evidence.example/r/94d620d1ec7ff74a0fe35c1b34ddff31df2dfc9d95d0884063584c6e29cec328?token=SHARETOKEN0123456789 |

## Cited pages

Web pages the graders cited that the run did not save. The witness fetched each itself; a judgement that relies on one cites the observation it made.

| page | page.live | statement | link |
|---|---|---|---|
| https://example.com/changelog | SUPPORTED | the page was live when observed | https://evidence.example/r/cf22d2a2c8f2549c0a121394fce6917544e2eb3cbc93cf46290e7e28fe07fedd?token=SHARETOKEN0123456789 |

## Totals

- claims: 5 listed, 3 selected (importance high or higher, at most 25); left out: high 0, medium 1, low 1
- argus verdicts: CONTRADICTED 1, EVIDENCED 1, NO EVIDENCE PUBLISHED 1
- witness, judge.supports: SUPPORTED 2
- witness, match.text: SUPPORTED 2
- witness, page.live: SUPPORTED 1
- witness, quote.in-source: NOT_SUPPORTED 1, SUPPORTED 3
- calls not sent or not answered: 1 (each says why in its claim below or in witness.jsonl)
- credits spent: 53 (quote checks 4, judged claims 22, page observations 0, keeps 9, shares 18)
- evidence bytes kept: 0 credits, no evidence bytes are kept

## Claims

### C-003

Claim: There is no free trial.

- rank: 1 of 5 listed
- importance: high
- why: A reader deciding whether to buy would act on the price being free or not.
- where: sources/example.com-pricing.html, line 3
- argus verdict: CONTRADICTED

| call | outcome | statement | link |
|---|---|---|---|
| quote.in-source ("There is no free trial.") | NOT SUPPORTED | quote-absent: the quote is not in the source | https://evidence.example/r/60189b2790629e4b91691acde353e97496c3ec738922a04bf0347eae4ae4a9ed?token=SHARETOKEN0123456789 |
| judge.supports | SUPPORTED | judged-contradicted: the evidence contradicts: There is no free trial. | https://evidence.example/r/8c584b03d2bb80e0af4bf723e30a357eb15266bad8f68f1361aab6d34b9668a6?token=SHARETOKEN0123456789 |

### C-002

Claim: Support answers within one business day. [...] Open source projects use it free of charge.

- rank: 2 of 5 listed
- importance: high
- why: It says what support and open source users get, and at what price.
- where: sources/example.com-index.html, line 4
- argus verdict: NO EVIDENCE PUBLISHED
- owner: the publisher (who could publish the evidence)

| call | outcome | statement | link |
|---|---|---|---|
| quote.in-source ("Support answers within one business day.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/0ad9450fa17b3a5103d81e751dc836331e12be7fc7ce1d8d3d3c2bc294f4f1e6?token=SHARETOKEN0123456789 |
| quote.in-source ("Open source projects use it free of charge.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/917c06481d3b0a3f33d0c26e180a1995ab8b3341997030c605aa9f96ce6e80a5?token=SHARETOKEN0123456789 |
| judge.supports | not sent | not sent: no evidence published, so there is nothing to judge (its only evidence would be its own sentence) |  |

### C-001

Claim: We ship every Friday.

- rank: 3 of 5 listed
- importance: high
- why: It is the central promise about how often the product changes.
- where: sources/example.com-index.html, line 2
- argus verdict: EVIDENCED

| call | outcome | statement | link |
|---|---|---|---|
| quote.in-source ("We ship every Friday.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/f42d6d42741f456528226c58b4d3cf814961b6aa5dbede138406d62f90bc5f41?token=SHARETOKEN0123456789 |
| judge.supports | SUPPORTED | judged-supports: the evidence supports: We ship every Friday. | https://evidence.example/r/60aa2831f46446a41a7a31390e7593d9dd65cd9cbb027f97e35b9e365c6d9f5d?token=SHARETOKEN0123456789 |

## Not a fact (opinion, goal, forecast)

Listed, never ranked, graded or sent to the witness: an opinion, a goal or a forecast says nothing these pages can show or contradict. A commitment of conduct ("we never sell your data") is not here: it is a claim above and can be contradicted.

none: the lister found no opinion, goal or forecast on these pages.

## Who this is not for

- not stated by the publisher (not shown: no statement of who this is not for was found on these pages)

## Limits

- Read: the pages the run saved (sources/ in the run folder), as the run fetched them, and the public repo when there is one. Not read: pages behind a sign-in, pages in other languages than the ones fetched, and pages outside the source list. A claim made only there is not in this report, and its absence is not a finding.
- A witness yes (SUPPORTED) from judge.supports means the evidence shows the claim, not that the evidence is true. A yes from any other check (such as quote.in-source or match.text) is about the page it names; that check does not judge the claim. No verdict or outcome here says a claim is true or false.
- Models: the argus-claims passes ran on prove claude-opus-5-5 (effort high), disprove claude-opus-5-5 (effort high); the witness's judge models are chosen by the witness service and are not recorded in this run; no second agent answered in this run.
- A claim the witness could not tell goes back to its author once (one round), with the part that is missing; there is no second round, so a claim still unclear after it stays unclear.

