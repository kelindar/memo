"""Prepare full evaluation inputs only after all fixed development checks pass."""

import beam
import dev
import fixtures
import run


def prepare():
    folder = dev.artifacts(full=True)
    ids = dev.manifest(full=True)
    frozen = dev.split(run.ROOT)
    for ds, n in dict(locomo=1986, longmemeval=500, supportbench=114, beam=900).items():
        if (
            len(ids[ds]) != n
            or len(set(ids[ds])) != n
            or not set(frozen[ds]) <= set(ids[ds])
        ):
            raise ValueError(ds)
    run.save(folder / "ids.json", ids)
    fixtures.prepare(folder)
    beam.prepare(folder)


if __name__ == "__main__":
    prepare()
