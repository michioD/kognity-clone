from __future__ import annotations

from collections.abc import AsyncGenerator
from sqlalchemy import event, text
from sqlalchemy.ext.asyncio import AsyncEngine, AsyncSession, async_sessionmaker, create_async_engine
from sqlalchemy.orm import DeclarativeBase

from app.config import settings


class Base(DeclarativeBase):
    pass


def _set_sqlite_pragma(dbapi_connection, _connection_record):
    cursor = dbapi_connection.cursor()
    cursor.execute("PRAGMA journal_mode=WAL;")
    cursor.execute("PRAGMA foreign_keys=ON;")
    cursor.execute("PRAGMA busy_timeout=10000;")
    cursor.close()


def build_engine(database_url: str | None = None) -> AsyncEngine:
    url = database_url or settings.resolved_database_url
    eng = create_async_engine(
        url,
        echo=False,
        future=True,
        connect_args={"check_same_thread": False} if url.startswith("sqlite") else {},
    )
    if url.startswith("sqlite"):
        event.listen(eng.sync_engine, "connect", _set_sqlite_pragma)
    return eng


engine = build_engine()
async_session_factory = async_sessionmaker(engine, expire_on_commit=False, class_=AsyncSession)


async def init_db(target_engine: AsyncEngine | None = None) -> None:
    settings.ensure_dirs()
    eng = target_engine or engine
    # Import models so metadata is populated
    import app.models  # noqa: F401

    async with eng.begin() as conn:
        await conn.run_sync(Base.metadata.create_all)
        # Create SQLite FTS5 virtual table for fast course material retrieval
        await conn.execute(
            text(
                """
                CREATE VIRTUAL TABLE IF NOT EXISTS course_passages_fts USING fts5(
                    content,
                    source_file,
                    course_id UNINDEXED,
                    page_number UNINDEXED,
                    passage_id UNINDEXED,
                    tokenize='porter unicode61'
                );
                """
            )
        )


async def get_db() -> AsyncGenerator[AsyncSession, None]:
    async with async_session_factory() as session:
        yield session
