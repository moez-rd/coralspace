import sys

from contract import run
from runner.build import build

sys.exit(run(build))
