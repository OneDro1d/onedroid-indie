# SPDX-License-Identifier: Apache-2.0
"""argus-claims.pyz's entry point: __main__.py in the zip .

It checks the Python version before it imports any toolkit module. It parses with the Python 3.7 grammar and holds no
f-strings, so an old Python prints the one line below instead of a SyntaxError from a toolkit module.
"""
import sys

FLOOR = (3, 12)


def floor_problem(version_info):
    """The refusal line for a Python older than FLOOR, or None."""
    if tuple(version_info[:2]) >= FLOOR:
        return None
    return "PYTHON_TOO_OLD: argus-claims needs Python %d.%d or newer; this is %d.%d.%d" % (
        FLOOR + tuple(version_info[:3]))


def run():
    problem = floor_problem(sys.version_info)
    if problem is not None:
        sys.stderr.write(problem + "\n")
        return 3
    import cli
    return cli.main(sys.argv[1:])


if __name__ == "__main__":
    sys.exit(run())
