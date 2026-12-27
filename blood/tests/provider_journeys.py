"""Run one additional public journey per isolated fixture."""
from collections import deque
import signal
import sys
from pathlib import Path

from importlib import import_module

from provider_case import CASES, MODULES
from household import watchdog
from providers import isolated, require


def locations(trace):
    directory = Path(__file__).parent
    allowed = {module + ".py" for module in MODULES}
    frames = deque(maxlen=6)
    while trace:
        path = Path(trace.tb_frame.f_code.co_filename)
        if path.parent == directory and path.name in allowed and 1 <= trace.tb_lineno <= 99999:
            frames.append(f"{path.name}:{trace.tb_lineno}")
        trace = trace.tb_next
    return " ".join(frames)


def run(case):
    peer = CASES[case]
    isolated(peer.aliases)
    import_module(peer.module).journey(case)


if __name__ == "__main__":
    signal.signal(signal.SIGALRM, watchdog)
    signal.alarm(90)
    try:
        require(len(sys.argv) == 2, "expected one case")
        run(sys.argv[1])
    except Exception as error:
        signal.alarm(0)
        frames = locations(error.__traceback__)
        reason = "fixture error"
        if isinstance(error, AssertionError):
            reason = "assertion"
        elif isinstance(error, TimeoutError):
            reason = "timeout"
        print(f"household failed: {reason} {frames}", file=sys.stderr)
        sys.exit(1)
    signal.alarm(0)
    print("PASS", flush=True)
