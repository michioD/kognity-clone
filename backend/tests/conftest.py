from __future__ import annotations

import pytest_asyncio

from app.db import init_db, open_db
from app.services.sympy_worker import sympy_worker


@pytest_asyncio.fixture
async def db_conn(tmp_path):
    db_file = tmp_path / "test_v2.db"
    await init_db(db_file)
    sympy_worker.start()
    conn = await open_db(db_file)
    try:
        yield conn
    finally:
        await conn.close()
