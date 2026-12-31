package httpapi

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestWorkspaceMediaPreviewIsOptInAndBounded(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	run := domain.Run{ID: "media-run", Status: "succeeded", ExecutionContext: domain.TelemetryContext{ProjectID: "platform"}}
	if err := f.s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	dir := f.e.RunWorkspace(run.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	picture := pngData.Bytes()
	large := make([]byte, workspaceFileLimit+1)
	copy(large, picture)
	for name, data := range map[string][]byte{"pic.PNG": picture, "wrong.png": []byte("not an image"), "binary.bin": picture, "large.png": large} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const file = "/api/runs/media-run/workspace/file?path="
	for _, path := range []string{"pic.PNG", "pic.PNG&media=1&ref=HEAD", "wrong.png&media=1", "binary.bin&media=1", "large.png&media=1"} {
		if rec := cvBRequest(t, f, http.MethodGet, file+path, nil, true); rec.Code != 400 {
			t.Errorf("%s: got %d, want 400", path, rec.Code)
		}
	}
	rec := cvBRequest(t, f, http.MethodGet, file+"pic.PNG&media=1", nil, true)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("preview: %d, headers=%v, body=%s", rec.Code, rec.Header(), rec.Body.Bytes()[:min(160, rec.Body.Len())])
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Disposition") != "" || !bytes.Equal(rec.Body.Bytes(), picture) {
		t.Fatalf("image was not returned cleanly: headers=%v", rec.Header())
	}
	dl := cvBRequest(t, f, http.MethodGet, file+"pic.PNG&media=1&download=1", nil, true)
	if dl.Code != 200 || dl.Header().Get("Content-Type") != "image/png" || dl.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(dl.Body.Bytes(), picture) {
		t.Fatalf("download: %d, headers=%v", dl.Code, dl.Header())
	}
	disp, params, err := mime.ParseMediaType(dl.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != "pic.PNG" {
		t.Fatalf("download disposition = %q (%v)", dl.Header().Get("Content-Disposition"), err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "shots"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shots", "验证截图.png"), picture, 0o600); err != nil {
		t.Fatal(err)
	}
	nested := cvBRequest(t, f, http.MethodGet, file+"shots/%E9%AA%8C%E8%AF%81%E6%88%AA%E5%9B%BE.png&media=1&download=1", nil, true)
	if nested.Code != 200 || !bytes.Equal(nested.Body.Bytes(), picture) {
		t.Fatalf("nested download: %d, headers=%v", nested.Code, nested.Header())
	}
	disp, params, err = mime.ParseMediaType(nested.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != "验证截图.png" {
		t.Fatalf("nested download disposition = %q (%v)", nested.Header().Get("Content-Disposition"), err)
	}
	req := httptest.NewRequest(http.MethodGet, file+"pic.PNG&media=1", nil)
	req.Header.Set("Range", "bytes=2-6")
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	f.h.ServeHTTP(rec, authedRequest(t, req, f.user))
	if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Range") != fmt.Sprintf("bytes 2-6/%d", len(picture)) || rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), picture[2:7]) {
		t.Fatalf("range: %d %v %x", rec.Code, rec.Header(), rec.Body.Bytes())
	}
}
