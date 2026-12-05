-- Migration: 000139_normalize_model_types (down)
-- Intentionally a no-op: reverting would recreate the dirty type values this
-- migration exists to remove. Normalization is lossless and safe to keep.
SELECT 1;
