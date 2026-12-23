# Claims check a-fixture

Source: a page. Records: private (each record has a share link). The verdicts are the argus-claims run's; the statements and outcomes are the OneDroid claim witness's. The links below are the witness's. A private record's share link is a secret: whoever has it reads the record until it expires. Do not publish this report unless the records are public.

The claims are ranked by how much each matters to a reader of the page, never by how easy it is to prove or disprove, and the ranking is made before any check, evidence or verdict exists, so it never sees one.

no questions given: ranked by importance to a reader

## Pages

| page | match.text | statement | link |
|---|---|---|---|
| https://example.com/ | SUPPORTED | the saved copy matches the live page | https://evidence.example/r/7e1371daa0ba2407ec6523ee5a9adae1883fe462caca52b3bf69d7e736112cad?token=SHARETOKEN0123456789 |
| https://example.com/pricing | SUPPORTED | the saved copy matches the live page | https://evidence.example/r/cc89e3b68425dbcc1eeb47420429cb541e818d3b69bc9e52f634591ef176cc7a?token=SHARETOKEN0123456789 |

## Cited pages

Web pages the graders cited that the run did not save. The witness fetched each itself; a judgement that relies on one cites the observation it made.

| page | page.live | statement | link |
|---|---|---|---|
| https://example.com/changelog | SUPPORTED | the page was live when observed | https://evidence.example/r/42d1fa95374493ed11e26682237a4aa890ecacfa4b5ebd4b24a04033d1eba6c9?token=SHARETOKEN0123456789 |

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
| quote.in-source ("There is no free trial.") | NOT SUPPORTED | quote-absent: the quote is not in the source | https://evidence.example/r/4da3a23376647977ead0c62f11bf8465c544cfdca32c9f6c1ced93c6ea70132f?token=SHARETOKEN0123456789 |
| judge.supports | SUPPORTED | judged-contradicted: the evidence contradicts: There is no free trial. | https://evidence.example/r/bf8881d91e02ca016b7a3266e3aabd03ccee64e4b377f023047564803a75bd2e?token=SHARETOKEN0123456789 |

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
| quote.in-source ("Support answers within one business day.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/a1593d68a81330d8036e64fee67bbb320138b4a8794271fd11d733996f7868ab?token=SHARETOKEN0123456789 |
| quote.in-source ("Open source projects use it free of charge.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/0f0b35f7b93ca07214e6e13f694fe105995d64bb2a9ab7d83b7d6a75ed6c492c?token=SHARETOKEN0123456789 |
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
| quote.in-source ("We ship every Friday.") | SUPPORTED | quote-found: the quote is in the source | https://evidence.example/r/94eba8ce892e2c1533de0a026e384a6bf6418fea73e7040728a3a831f1688eef?token=SHARETOKEN0123456789 |
| judge.supports | SUPPORTED | judged-supports: the evidence supports: We ship every Friday. | https://evidence.example/r/fc6f54bf4c9f3a76a267718448167ebde956eeac82b0651300557dc832e0879c?token=SHARETOKEN0123456789 |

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

