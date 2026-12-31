## Memory benchmarks

Before merging a retrieval or reader change, run `go run ./cmd/bench`
from the repository root. Check the paired stratified results for
SupportBench, PrecisionMemBench, LoCoMo, REALTALK, LongMemEval-S and both BEAM scales.
Preserve the embedding cache. Report missing inputs and regressions.
Avoid paid full judging when the sample shows no improvement.

Publish only complete evaluations. Never quote regression sample scores
or commit local reports. Run `go run ./cmd/bench run --full` on the trusted
reference and freeze it with
`go run ./cmd/bench baseline .locomo/bench/go-full.json`. Keep the same
baseline throughout an experiment. Refresh only after full validation.

The internal check covers all SupportBench and PrecisionMemBench cases.
It samples LoCoMo and REALTALK by category and conversation, LongMemEval-S by type and
abstention, and complete BEAM histories by domain. Within each group,
systematic sampling spreads cases across prior scores. Changes in the
candidate never influence selection. Confirm changes on full runs.
