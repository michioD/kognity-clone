from __future__ import annotations

import subprocess
import sys
import textwrap
from dataclasses import dataclass


@dataclass
class SymPyVerificationResult:
    passed: bool
    stdout: str
    stderr: str
    error: str = ""
    timed_out: bool = False


SANDBOX_PRELUDE = textwrap.dedent(
    """
    import builtins as _builtins

    _ALLOWED_MODULES = {
        "sympy", "numpy", "math", "cmath", "fractions", "decimal",
        "itertools", "functools", "json", "re", "statistics", "numbers",
        "operator", "collections", "mpmath",
    }
    _real_import = _builtins.__import__

    def _safe_import(name, globals=None, locals=None, fromlist=(), level=0):
        root = (name or "").split(".")[0]
        if root not in _ALLOWED_MODULES:
            raise ImportError(f"Blocked module in SymPy verifier sandbox: {name}")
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
    """
)

FORBIDDEN_PATTERNS = (
    "import os",
    "from os",
    "import sys",
    "from sys",
    "import subprocess",
    "from subprocess",
    "import socket",
    "from socket",
    "import shutil",
    "__subclasses__",
    "__globals__",
    "open(",
)


def run_sympy_verification(sympy_code: str, timeout_seconds: float = 5.0) -> SymPyVerificationResult:
    """Execute a SymPy verification script inside a restricted subprocess with a strict 5s timeout."""
    code = (sympy_code or "").strip()
    if not code:
        return SymPyVerificationResult(passed=False, stdout="", stderr="", error="Empty verification script")

    if "# NON_SYMBOLIC" in code:
        return SymPyVerificationResult(passed=True, stdout="NON_SYMBOLIC", stderr="", error="")

    for pat in FORBIDDEN_PATTERNS:
        if pat in code:
            return SymPyVerificationResult(
                passed=False,
                stdout="",
                stderr="",
                error=f"Security violation: forbidden construct '{pat}' detected",
            )

    # Indent user verification script inside restricted exec namespace
    runner = (
        f"{SANDBOX_PRELUDE}\n"
        f"_code = {code!r}\n"
        f"_env = {{'__builtins__': _SAFE_BUILTINS}}\n"
        f"exec(compile(_code, '<sympy_verify>', 'exec'), _env, _env)\n"
    )

    try:
        proc = subprocess.run(
            [sys.executable, "-I", "-c", runner],
            capture_output=True,
            text=True,
            timeout=timeout_seconds,
            check=False,
        )
    except subprocess.TimeoutExpired:
        return SymPyVerificationResult(
            passed=False,
            stdout="",
            stderr="",
            error=f"SymPy verification timed out after {timeout_seconds}s",
            timed_out=True,
        )
    except Exception as exc:
        return SymPyVerificationResult(passed=False, stdout="", stderr="", error=str(exc))

    stdout = (proc.stdout or "").strip()
    stderr = (proc.stderr or "").strip()
    if proc.returncode == 0:
        return SymPyVerificationResult(passed=True, stdout=stdout, stderr=stderr, error="")
    return SymPyVerificationResult(
        passed=False,
        stdout=stdout,
        stderr=stderr,
        error=stderr or f"Exited with code {proc.returncode}",
    )
