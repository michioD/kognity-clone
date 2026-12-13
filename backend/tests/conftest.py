from __future__ import annotations

import pytest_asyncio
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.database import build_engine, init_db


@pytest_asyncio.fixture
async def db_session(tmp_path):
    db_file = tmp_path / "test_app.db"
    eng = build_engine(f"sqlite+aiosqlite:///{db_file}")
    await init_db(eng)
    session_factory = async_sessionmaker(eng, expire_on_commit=False, class_=AsyncSession)
    async with session_factory() as session:
        yield session
    await eng.dispose()
