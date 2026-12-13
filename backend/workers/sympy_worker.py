import builtins as _builtins
import contextlib
import fractions
import io
import json
import math
import sys

import numpy as np
import sympy as sp

_ALLOWED_MODULES = {
    "sympy", "numpy", "math", "cmath", "fractions", "decimal",
    "itertools", "functools", "json", "re", "statistics", "numbers",
    "operator", "collections", "mpmath",
}
_real_import = _builtins.__import__


def _safe_import(name, globals=None, locals=None, fromlist=(), level=0):
    root = (name or "").split(".")[0]
    if root not in _ALLOWED_MODULES:
        raise ImportError(f"Blocked module in SymPy sandbox: {name}")
    return _real_import(name, globals, locals, fromlist, level)


_SAFE_BUILTINS = {
    k: getattr(_builtins, k)
    for k in (
        "abs", "all", "any", "bool", "bin", "chr", "complex", "dict", "divmod",
        "enumerate", "filter", "float", "format", "frozenset", "hex", "int",
        "isinstance", "issubclass", "len", "list", "map", "max", "min", "next",
        "oct", "ord", "pow", "print", "range", "repr", "reversed", "round",
        "set", "slice", "sorted", "str", "sum", "tuple", "type", "zip",
        "Exception", "AssertionError", "ValueError", "TypeError", "ZeroDivisionError",
        "KeyError", "IndexError", "RuntimeError", "ImportError",
    )
}
_SAFE_BUILTINS["__import__"] = _safe_import

# Signal readiness immediately once sympy + numpy are warm in memory
sys.stdout.write(json.dumps({"ready": True}) + "\n")
sys.stdout.flush()

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        req = json.loads(line)
        op = req.get("op", "verify")
        if op == "equiv":
            u_str = req["user_expr"]
            r_str = req["ref_expr"]
            u = sp.sympify(u_str.replace("^", "**").replace("$", "").strip())
            r = sp.sympify(r_str.replace("^", "**").replace("$", "").strip())
            diff = sp.simplify(u - r)
            eq = bool(diff == 0)
            if not eq and not diff.free_symbols:
                eq = abs(complex(diff.evalf())) < 1e-6
            resp = {"passed": eq, "stdout": "EQUIV: OK" if eq else "EQUIV: MISMATCH", "error": ""}
        else:
            code = req["code"]
            buf = io.StringIO()
            env = {
                "__builtins__": _SAFE_BUILTINS,
                "sp": sp,
                "sympy": sp,
                "np": np,
                "math": math,
                "fractions": fractions,
            }
            with contextlib.redirect_stdout(buf):
                exec(compile(code, "<warm_sympy>", "exec"), env, env)
            resp = {"passed": True, "stdout": buf.getvalue().strip(), "error": ""}
    except Exception as exc:
        resp = {"passed": False, "stdout": "", "error": f"{type(exc).__name__}: {exc}"}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
