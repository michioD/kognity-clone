from __future__ import annotations

from app.services.sympy_verifier import run_sympy_verification


def test_sympy_verifier_passes_valid_algebra():
    code = (
        "import sympy as sp\n"
        "x = sp.Symbol('x')\n"
        "expr = sp.expand((x + 2)**2)\n"
        "assert sp.simplify(expr - (x**2 + 4*x + 4)) == 0\n"
        "print('VERIFIED: OK')\n"
    )
    res = run_sympy_verification(code, timeout_seconds=5.0)
    assert res.passed is True
    assert "VERIFIED: OK" in res.stdout


def test_sympy_verifier_fails_bad_assertion():
    code = "import sympy as sp\nassert sp.Rational(1, 2) == sp.Rational(1, 3)\n"
    res = run_sympy_verification(code, timeout_seconds=5.0)
    assert res.passed is False
    assert "AssertionError" in res.error


def test_sympy_verifier_blocks_unsafe_imports():
    res = run_sympy_verification("import os\nprint(os.listdir('.'))", timeout_seconds=5.0)
    assert res.passed is False
    assert "forbidden" in res.error.lower() or "blocked" in res.error.lower()


def test_sympy_verifier_enforces_timeout():
    res = run_sympy_verification("while True:\n    pass\n", timeout_seconds=0.8)
    assert res.passed is False
    assert res.timed_out is True
