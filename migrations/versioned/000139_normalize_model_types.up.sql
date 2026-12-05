-- Migration: 000139_normalize_model_types
-- Older clients and catalogs wrote model.type with non-canonical casing
-- ("embedding", "chat", "knowledge_qa", ...). Canonicalize existing rows so
-- lookups can rely on the API constants. SQL is kept portable between
-- PostgreSQL and SQLite.
UPDATE models SET type='Embedding' WHERE lower(type)='embedding' AND type<>'Embedding';
UPDATE models SET type='KnowledgeQA' WHERE lower(type) IN ('knowledgeqa','knowledge_qa','qa','chat') AND type<>'KnowledgeQA';
UPDATE models SET type='VLLM' WHERE lower(type) IN ('vllm','vlm') AND type<>'VLLM';
UPDATE models SET type='Rerank' WHERE lower(type)='rerank' AND type<>'Rerank';
UPDATE models SET type='ASR' WHERE lower(type)='asr' AND type<>'ASR';
