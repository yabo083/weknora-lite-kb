package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/gin-gonic/gin"
)

type healthPayload struct {
	Status string `json:"status"`
	OCR    struct {
		Ready          bool   `json:"ready"`
		Engine         string `json:"engine"`
		TessdataDir    string `json:"tessdataDir"`
		TesseractFound bool   `json:"tesseractFound"`
		PdftoppmFound  bool   `json:"pdftoppmFound"`
	} `json:"ocr"`
}

func writeHealthTool(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

func requestHealth(t *testing.T, r *gin.Engine) healthPayload {
	t.Helper()
	recorder := httptest.NewRecorder()
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", recorder.Code)
	}
	var payload healthPayload
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health payload %q: %v", recorder.Body.String(), err)
	}
	if payload.Status != "ok" {
		t.Fatalf("status = %q, want ok", payload.Status)
	}
	return payload
}

func TestHealthReportsOCRReadiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bin := t.TempDir()
	writeHealthTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then
printf 'chi_sim\neng\n'
exit 0
fi
exit 1`)
	writeHealthTool(t, bin, "pdftoppm", "exit 0")
	t.Setenv("PATH", bin)
	tessdata := t.TempDir()
	for _, name := range []string{"chi_sim.traineddata", "eng.traineddata"} {
		if err := os.WriteFile(filepath.Join(tessdata, name), []byte("pack"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	t.Setenv("WEKNORA_TESSDATA_DIR", tessdata)
	t.Setenv("WEKNORA_WEB_DIR", t.TempDir())

	r := NewRouter(RouterParams{
		Config:             &config.Config{},
		SystemHandler:      &handler.SystemHandler{},
		MCPServer:          &mcpserver.Server{},
		MCPEndpointService: &stubMCPEndpointServiceForRoutes{},
	})
	payload := requestHealth(t, r)
	if !payload.OCR.Ready || !payload.OCR.TesseractFound || !payload.OCR.PdftoppmFound {
		t.Fatalf("ocr = %+v, want ready with bundled packs and tools", payload.OCR)
	}
	if payload.OCR.Engine != "tesseract" {
		t.Fatalf("ocr.engine = %q, want tesseract", payload.OCR.Engine)
	}
	if payload.OCR.TessdataDir != tessdata {
		t.Fatalf("ocr.tessdataDir = %q, want %q", payload.OCR.TessdataDir, tessdata)
	}
}

func TestHealthReportsOCRNotReadyWithoutTesseract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("WEKNORA_TESSDATA_DIR", t.TempDir())
	t.Setenv("WEKNORA_WEB_DIR", t.TempDir())

	r := NewRouter(RouterParams{
		Config:             &config.Config{},
		SystemHandler:      &handler.SystemHandler{},
		MCPServer:          &mcpserver.Server{},
		MCPEndpointService: &stubMCPEndpointServiceForRoutes{},
	})
	payload := requestHealth(t, r)
	if payload.OCR.Ready || payload.OCR.TesseractFound {
		t.Fatalf("ocr = %+v, want not ready without tesseract", payload.OCR)
	}
}
