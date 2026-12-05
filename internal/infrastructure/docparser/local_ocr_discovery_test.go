package docparser

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTraineddata creates a fake tessdata directory holding the named packs.
func writeTraineddata(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fake-pack"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func TestResolveTessdataDirOrder(t *testing.T) {
	root := t.TempDir()
	explicit := filepath.Join(root, "explicit")
	exeDir := filepath.Join(root, "bin")
	workingDir := filepath.Join(root, "work")
	writeTraineddata(t, explicit, "chi_sim.traineddata")
	writeTraineddata(t, filepath.Join(exeDir, "tessdata"), "eng.traineddata")
	writeTraineddata(t, filepath.Join(workingDir, "tessdata"), "chi_sim.traineddata")
	exePath := filepath.Join(exeDir, "weknora-lite")

	cases := []struct {
		name       string
		explicit   string
		exePath    string
		workingDir string
		want       string
	}{
		{name: "explicit wins", explicit: explicit, exePath: exePath, workingDir: workingDir, want: explicit},
		{name: "invalid explicit falls back to exe dir", explicit: filepath.Join(root, "missing"), exePath: exePath, workingDir: workingDir, want: filepath.Join(exeDir, "tessdata")},
		{name: "empty explicit dir without packs", explicit: root, exePath: exePath, workingDir: workingDir, want: filepath.Join(exeDir, "tessdata")},
		{name: "exe dir missing falls back to cwd", explicit: "", exePath: filepath.Join(root, "other", "weknora-lite"), workingDir: workingDir, want: filepath.Join(workingDir, "tessdata")},
		{name: "nothing available keeps system default", explicit: "", exePath: "", workingDir: filepath.Join(root, "empty"), want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveTessdataDir(tc.explicit, tc.exePath, tc.workingDir); got != tc.want {
				t.Fatalf("resolveTessdataDir = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTesseractEnvUsesDiscoveredTessdata(t *testing.T) {
	tessdata := t.TempDir()
	writeTraineddata(t, tessdata, "chi_sim.traineddata", "eng.traineddata")
	t.Setenv("WEKNORA_TESSDATA_DIR", tessdata)
	t.Setenv("TESSDATA_PREFIX", "/stale")

	env := tesseractEnv()
	found := ""
	occurrences := 0
	for _, entry := range env {
		if entry == "TESSDATA_PREFIX="+tessdata {
			found = entry
			occurrences++
		}
		if entry == "TESSDATA_PREFIX=/stale" {
			t.Fatalf("stale TESSDATA_PREFIX leaked into child env")
		}
	}
	if found == "" {
		t.Fatalf("TESSDATA_PREFIX=%s missing from child env %v", tessdata, env)
	}
	if occurrences != 1 {
		t.Fatalf("TESSDATA_PREFIX set %d times, want once", occurrences)
	}
}

func TestTesseractEnvNilWithoutTessdata(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEKNORA_TESSDATA_DIR", "")
	t.Setenv("TESSDATA_PREFIX", "/stale")
	if env := tesseractEnv(); env != nil {
		t.Fatalf("tesseractEnv = %v, want nil (system default)", env)
	}
}

func TestLocalOCRHealthSnapshot(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then
printf 'chi_sim\neng\n'
exit 0
fi
exit 1`)
	writeFakePDFTool(t, bin, "pdftoppm", `exit 0`)
	t.Setenv("PATH", bin)
	tessdata := t.TempDir()
	writeTraineddata(t, tessdata, "chi_sim.traineddata", "eng.traineddata")
	t.Setenv("WEKNORA_TESSDATA_DIR", tessdata)

	status := LocalOCRHealthSnapshot()
	if !status.Ready || !status.TesseractFound || !status.PdftoppmFound {
		t.Fatalf("status = %+v, want ready with both tools", status)
	}
	if status.Engine != "tesseract" {
		t.Fatalf("engine = %q, want tesseract", status.Engine)
	}
	if status.TessdataDir != tessdata {
		t.Fatalf("tessdataDir = %q, want %q", status.TessdataDir, tessdata)
	}

	// A partial pack is discoverable for OCR runs but not ready.
	if err := os.Remove(filepath.Join(tessdata, "eng.traineddata")); err != nil {
		t.Fatalf("remove eng pack: %v", err)
	}
	if partial := LocalOCRHealthSnapshot(); partial.Ready {
		t.Fatalf("status = %+v, want not ready without eng pack", partial)
	}
}

func TestLocalOCRHealthSnapshotSystemDefault(t *testing.T) {
	t.Chdir(t.TempDir())
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then
printf 'chi_sim\neng\n'
exit 0
fi
exit 1`)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_TESSDATA_DIR", "")

	status := LocalOCRHealthSnapshot()
	if !status.Ready {
		t.Fatalf("status = %+v, want ready from tesseract language list", status)
	}
	if status.TessdataDir != "" {
		t.Fatalf("tessdataDir = %q, want empty for system default", status.TessdataDir)
	}
}

func TestLocalOCRHealthSnapshotWithoutTesseract(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	tessdata := t.TempDir()
	writeTraineddata(t, tessdata, "chi_sim.traineddata", "eng.traineddata")
	t.Setenv("WEKNORA_TESSDATA_DIR", tessdata)

	status := LocalOCRHealthSnapshot()
	if status.Ready || status.TesseractFound {
		t.Fatalf("status = %+v, want not ready without tesseract", status)
	}
	if status.PdftoppmFound {
		t.Fatalf("pdftoppmFound = true with empty PATH")
	}
}
