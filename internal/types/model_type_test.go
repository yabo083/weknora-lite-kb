package types

import "testing"

func TestNormalizeModelType(t *testing.T) {
	tests := []struct {
		name string
		in   ModelType
		want ModelType
	}{
		{"canonical embedding", ModelTypeEmbedding, ModelTypeEmbedding},
		{"lowercase embedding", "embedding", ModelTypeEmbedding},
		{"mixed case embedding", "EmBeDdInG", ModelTypeEmbedding},
		{"knowledgeqa", "knowledgeqa", ModelTypeKnowledgeQA},
		{"knowledge_qa", "knowledge_qa", ModelTypeKnowledgeQA},
		{"qa", "qa", ModelTypeKnowledgeQA},
		{"chat", "chat", ModelTypeKnowledgeQA},
		{"upper chat", "CHAT", ModelTypeKnowledgeQA},
		{"canonical knowledgeqa", ModelTypeKnowledgeQA, ModelTypeKnowledgeQA},
		{"vllm", "vllm", ModelTypeVLLM},
		{"vlm", "vlm", ModelTypeVLLM},
		{"upper vlm", "VLM", ModelTypeVLLM},
		{"canonical vllm", ModelTypeVLLM, ModelTypeVLLM},
		{"lowercase rerank", "rerank", ModelTypeRerank},
		{"canonical rerank", ModelTypeRerank, ModelTypeRerank},
		{"unknown kept as-is", "SomethingElse", "SomethingElse"},
		{"lowercase asr", "asr", ModelTypeASR},
		{"mixed case asr", "AsR", ModelTypeASR},
		{"canonical asr", ModelTypeASR, ModelTypeASR},
		{"empty kept as-is", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeModelType(tt.in); got != tt.want {
				t.Fatalf("NormalizeModelType(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
