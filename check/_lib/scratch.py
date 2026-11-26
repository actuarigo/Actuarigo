"""A check's scratch folders: made by mkdtemp, removed when the check exits, whether it
passes, prints FAIL or stops on an error (atexit runs on sys.exit too). Each engine run a
check makes writes its outputs here, a few hundred MB for the larger ones, so a folder left
behind fills /tmp over repeated tools/run_outputs.sh runs."""
import atexit
import shutil
import tempfile


def mkdtemp(**kw):
    """tempfile.mkdtemp, with the folder removed at exit."""
    d = tempfile.mkdtemp(**kw)
    atexit.register(shutil.rmtree, d, True)
    return d
