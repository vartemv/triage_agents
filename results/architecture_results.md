# Architecture experiment results

Cost assumes $0.002/1K tokens.

Mean +/- stddev across 3 runs.

| architecture | mean latency (ms) | p95 latency (ms) | LLM calls/incident | tokens/incident | est. cost/incident | correct decisions |
|---|---|---|---|---|---|---|
| single-agent | 16488.2 (+/- 1719.4) | 47302.5 (+/- 4684.5) | 1.00 (+/- 0.00) | 2789 (+/- 24) | $0.00558 (+/- 0.00005) | 32.0% (+/- 0.0%) [75 decisions over 3 runs x 25 incidents] |
| orchestration | 7259.0 (+/- 579.9) | 10888.4 (+/- 1330.4) | 2.00 (+/- 0.00) | 4486 (+/- 24) | $0.00897 (+/- 0.00005) | 60.0% (+/- 0.0%) [75 decisions over 3 runs x 25 incidents] |
| choreography | 6763.8 (+/- 153.1) | 9638.7 (+/- 480.7) | 2.00 (+/- 0.00) | 4468 (+/- 25) | $0.00894 (+/- 0.00005) | 60.0% (+/- 0.0%) [75 decisions over 3 runs x 25 incidents] |