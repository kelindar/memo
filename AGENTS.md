## Memory benchmarks

Before merging a retrieval or reader change, run `python bench/run.py`
from the repository root. Check the paired stratified results for
SupportBench, PrecisionMemBench, LoCoMo, LongMemEval-S and both BEAM scales.
Preserve the embedding cache. Report missing inputs and regressions.
Avoid paid full judging when the sample shows no improvement.
