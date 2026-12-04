# RAG benchmark fixtures

These files are the checked-in evidence for the RAG optimization described in
`/CHANGELOG.md`.

- `rag_before.json` — metrics from the shipped `HybridSearchService::search` and
  `MemoryRetrievalService::retrieve_related_memos` before the related-memo gate
  change.
- `rag_after.json` — the same run after the tag-aware gate change.
- `rag_unit_tests.txt` — output of `cargo test rag_ -- --nocapture --test-threads=1`
  against a disposable Postgres+pgvector database with real
  `qwen/qwen3-embedding-8b` embeddings.
- `bot_diversity_production_after.json` — production verification after deploying angle prompts: same memo content, 9 replies, before/after diversity metrics.
- `bot_diversity_ab.json` — A/B metrics for bot reply diversity: production baseline vs angle-only prompt vs angle + per-bot temperature, including topic coverage.
- `tuning_results.json` — full 456-config RelatedMemos grid and 45-config
  HybridSearch grid with tuning/holdout metrics; the current defaults were
  retained because the tuning-selected config did not beat them on holdout.

The corpus, ground-truth queries, and metrics implementation live in
`server/src/services/rag_benchmark.rs`. To reproduce, start a disposable
pgvector database and provide the embedding provider via environment variables:

```bash
RAG_TEST_DATABASE_URL='postgres://ragtest:ragtest@127.0.0.1:55433/ragtest' \
RAG_EMBEDDING_BASE_URL='https://api.ppio.com/openai' \
RAG_EMBEDDING_API_KEY='<provider key>' \
RAG_EMBEDDING_MODEL='qwen/qwen3-embedding-8b' \
RAG_BENCHMARK_OUT=server/benchmarks/rag_after.json \
cargo test rag_ -- --nocapture --test-threads=1
```

Never commit provider keys; pass them through the environment.
