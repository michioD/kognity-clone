from __future__ import annotations

import ast
import contextlib
import io
import json
import selectors
import subprocess
import sys
import threading
import time
from dataclasses import dataclass

FORBIDDEN_MODULES = {
    "os",
    "sys",
    "subprocess",
    "socket",
    "pathlib",
    "shutil",
    "ctypes",
    "importlib",
    "multiprocessing",
    "threading",
    "pty",
    "fcntl",
    "resource",
    "signal",
    "urllib",
    "http",
    "httpx",
    "requests",
}

FORBIDDEN_CALLS = {"open", "exec", "eval", "__import__", "compile", "input", "breakpoint"}

FORBIDDEN_ATTRS = {
    "__subclasses__",
    "__globals__",
    "__builtins__",
    "__code__",
    "__closure__",
    "__import__",
    "__mro__",
    "__bases__",
}

WORKER_BOOTSTRAP = r"""
import builtins as _builtins
import contextlib
import io
import json
import sys
import traceback
import sympy as sp
import numpy as np
import math
import fractions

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
            env = {"__builtins__": _SAFE_BUILTINS, "sp": sp, "sympy": sp, "np": np, "math": math, "fractions": fractions}
            with contextlib.redirect_stdout(buf):
                exec(compile(code, "<warm_sympy>", "exec"), env, env)
            resp = {"passed": True, "stdout": buf.getvalue().strip(), "error": ""}
    except Exception as exc:
        resp = {"passed": False, "stdout": "", "error": f"{type(exc).__name__}: {exc}"}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
"""


@dataclass
class SymPyResult:
    passed: bool
    stdout: str
    error: str = ""
    timed_out: bool = False
    latency_ms: float = 0.0


def validate_sympy_ast(code: str) -> str | None:
    """AST static safety check before executing code inside the warm worker."""
    try:
        tree = ast.parse(code)
    except SyntaxError as exc:
        return f"SyntaxError: {exc}"

    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                root = alias.name.split(".")[0]
                if root in FORBIDDEN_MODULES:
                    return f"Security violation: forbidden import '{root}'"
        elif isinstance(node, ast.ImportFrom):
            root = (node.module or "").split(".")[0]
            if root in FORBIDDEN_MODULES:
                return f"Security violation: forbidden import from '{root}'"
        elif isinstance(node, ast.Call):
            if isinstance(node.func, ast.Name) and node.func.id in FORBIDDEN_CALLS:
                return f"Security violation: forbidden call '{node.func.id}()'"
        elif isinstance(node, ast.Attribute):
            if node.attr in FORBIDDEN_ATTRS:
                return f"Security violation: forbidden attribute '{node.attr}'"
    return None


class WarmSymPyWorker:
    """
    Persistent warm SymPy worker process communicating over stdin/stdout pipe.
    Avoids subprocess cold-start latency (<10ms warm checks) with AST safety checks
    and hard per-task timeout + automatic restart on timeout or crash.
    """

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._proc: subprocess.Popen[str] | None = None

    def start(self) -> None:
        with self._lock:
            self._ensure_running_locked()

    def _kill_locked(self) -> None:
        if self._proc is not None:
            with contextlib.suppress(Exception):
                self._proc.kill()
            with contextlib.suppress(Exception):
                self._proc.wait(timeout=1.0)
            self._proc = None

    def _ensure_running_locked(self) -> None:
        if self._proc is not None and self._proc.poll() is None:
            return
        self._kill_locked()
        proc = subprocess.Popen(
            [sys.executable, "-I", "-u", "-c", WORKER_BOOTSTRAP],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            bufsize=1,
        )
        # Wait up to 10s for warm import readiness
        sel = selectors.DefaultSelector()
        assert proc.stdout is not None
        sel.register(proc.stdout, selectors.EVENT_READ)
        events = sel.select(timeout=10.0)
        sel.close()
        if not events:
            with contextlib.suppress(Exception):
                proc.kill()
            raise RuntimeError("Warm SymPy worker failed to initialize within 10s")
        ready_line = proc.stdout.readline().strip()
        if not ready_line or not json.loads(ready_line).get("ready"):
            with contextlib.suppress(Exception):
                proc.kill()
            raise RuntimeError("Warm SymPy worker failed readiness handshake")
        self._proc = proc

    def stop(self) -> None:
        with self._lock:
            self._kill_locked()

    def _send_request(self, payload: dict, timeout_seconds: float) -> SymPyResult:
        t0 = time.perf_counter()
        with self._lock:
            self._ensure_running_locked()
            assert self._proc is not None and self._proc.stdin is not None and self._proc.stdout is not None
            try:
                self._proc.stdin.write(json.dumps(payload) + "\n")
                self._proc.stdin.flush()
            except Exception:
                # Worker died before write; restart once and retry
                self._kill_locked()
                self._ensure_running_locked()
                assert self._proc is not None and self._proc.stdin is not None
                self._proc.stdin.write(json.dumps(payload) + "\n")
                self._proc.stdin.flush()

            sel = selectors.DefaultSelector()
            sel.register(self._proc.stdout, selectors.EVENT_READ)
            events = sel.select(timeout=timeout_seconds)
            sel.close()

            elapsed_ms = round((time.perf_counter() - t0) * 1000, 2)
            if not events:
                # Hard timeout exceeded: kill hung worker and auto-restart warm replacement
                self._kill_locked()
                with contextlib.suppress(Exception):
                    self._ensure_running_locked()
                return SymPyResult(
                    passed=False,
                    stdout="",
                    error=f"SymPy verification timed out after {timeout_seconds}s",
                    timed_out=True,
                    latency_ms=elapsed_ms,
                )

            resp_line = self._proc.stdout.readline().strip()
            if not resp_line:
                self._kill_locked()
                with contextlib.suppress(Exception):
                    self._ensure_running_locked()
                return SymPyResult(
                    passed=False,
                    stdout="",
                    error="Warm SymPy worker exited unexpectedly (auto-restarted)",
                    latency_ms=elapsed_ms,
                )

            data = json.loads(resp_line)
            return SymPyResult(
                passed=bool(data.get("passed", False)),
                stdout=str(data.get("stdout", "")),
                error=str(data.get("error", "")),
                timed_out=False,
                latency_ms=elapsed_ms,
            )

    def verify_script(self, code: str, timeout_seconds: float = 5.0) -> SymPyResult:
        clean = (code or "").strip()
        if not clean:
            return SymPyResult(passed=False, stdout="", error="Empty verification script")
        if "# NON_SYMBOLIC" in clean:
            return SymPyResult(passed=True, stdout="NON_SYMBOLIC", latency_ms=0.1)

        ast_err = validate_sympy_ast(clean)
        if ast_err:
            return SymPyResult(passed=False, stdout="", error=ast_err)

        return self._send_request({"op": "verify", "code": clean}, timeout_seconds=timeout_seconds)

    def check_equivalence(self, user_expr: str, ref_expr: str, timeout_seconds: float = 2.0) -> bool:
        if not (user_expr or "").strip() or not (ref_expr or "").strip():
            return False
        res = self._send_request(
            {"op": "equiv", "user_expr": user_expr, "ref_expr": ref_expr},
            timeout_seconds=timeout_seconds,
        )
        return res.passed


sympy_worker = WarmSymPyWorker()
