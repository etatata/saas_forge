// m1-revalidate performs one explicit verification per original stage, without
// merchant billing or publication. It is never registered as an HTTP endpoint.
package main

import (
	"bytes"
	"context"
	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/media"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type profile struct {
	Controls                                                                                                     *application.M1ExecutionControlProfile
	WorkspaceID, TaskID, ObjectDirectory, MediaImage, CompositionDirectory                                       string
	Models                                                                                                       map[string]application.M1ModelLimit
	Budget                                                                                                       ai.ExecutionBudgetPolicy
	DatabaseTimeout, ScriptTimeout, ImageTimeout, VideoWait, VideoPollInterval, CompositionTimeout, CaptureKeyID string
}

func decodeProfile(raw []byte) (profile, error) {
	var p profile
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&p); e != nil {
		return p, errors.New("invalid profile")
	}
	if _, e := p.executionControls(); e != nil {
		return p, errors.New("invalid profile")
	}
	return p, nil
}
func (p profile) executionControls() (*ai.ExecutionControlPolicy, error) {
	// Existing profiles can still read their original cached evidence. A missing
	// policy is refused by the application before any new POST.
	if p.Controls == nil {
		return nil, nil
	}
	return p.Controls.Policy()
}

func protectedFile(path string) ([]byte, error) {
	i, e := os.Lstat(path)
	if e != nil || !i.Mode().IsRegular() || i.Mode().Perm()&0077 != 0 || i.Size() > 65536 {
		return nil, errors.New("protected input unavailable")
	}
	return os.ReadFile(path)
}
func run() error {
	phase := flag.String("phase", "", "image, review, video, compose or amend-budget")
	directory := flag.String("directory", "", "protected validation output directory")
	sha := flag.String("sha256", "", "exact inspected image SHA")
	evidence := flag.String("evidence", "", "protected evidence file")
	amendment := flag.String("amendment-id", "", "immutable call-cap amendment UUID")
	flag.Parse()
	if *phase != "image" && *phase != "review" && *phase != "video" && *phase != "amend-budget" && *phase != "compose" {
		return errors.New("explicit validation phase required")
	}
	if !filepath.IsAbs(*directory) {
		return errors.New("absolute output directory required")
	}
	if e := os.MkdirAll(*directory, 0700); e != nil {
		return e
	}
	i, e := os.Lstat(*directory)
	if e != nil || !i.IsDir() || i.Mode().Perm()&0077 != 0 || i.Mode()&os.ModeSymlink != 0 {
		return errors.New("protected directory required")
	}
	raw, e := protectedFile(os.Getenv("M1_GENERATION_PROFILE"))
	if e != nil {
		return e
	}
	p, e := decodeProfile(raw)
	if e != nil {
		return e
	}
	controls, e := p.executionControls()
	if e != nil {
		return e
	}
	duration := func(s string) time.Duration { v, _ := time.ParseDuration(s); return v }
	ctx := context.Background()
	runtime, close, e := identityruntime.OpenFromEnvForRole(ctx, "command")
	if e != nil {
		return e
	}
	defer close()
	if runtime == nil {
		return errors.New("database unavailable")
	}
	create, e := creationstore.NewService(runtime.Transactions, nil).InputConfigFromEnv(creationstore.InputPorts(runtime.Transactions, creationstore.ReferenceQueries{}))
	if e != nil {
		return e
	}
	objects, e := filevault.NewLocalStore(p.ObjectDirectory)
	if e != nil {
		return e
	}
	validator := filevault.DockerValidator{Image: p.MediaImage}
	asset := assets.New(application.AssetsConfig(runtime.Identity, runtime.Transactions, create), objects, validator, time.Now)
	key, e := base64.StdEncoding.DecodeString(os.Getenv("M1_EVIDENCE_KEY"))
	if e != nil {
		return errors.New("evidence key unavailable")
	}
	cfg := application.M1GenerationConfig{Controls: controls, Models: p.Models, WorkspaceID: p.WorkspaceID, TaskID: p.TaskID, Objects: objects, Validator: validator, Clock: time.Now, BaseURL: os.Getenv("M1_BAILIAN_BASE_URL"), APIKey: os.Getenv("M1_BAILIAN_API_KEY"), Client: &http.Client{Timeout: duration(p.VideoWait)}, DatabaseTimeout: duration(p.DatabaseTimeout), ScriptTimeout: duration(p.ScriptTimeout), ImageTimeout: duration(p.ImageTimeout), VideoWait: duration(p.VideoWait), VideoPollInterval: duration(p.VideoPollInterval), Budget: p.Budget, Capture: ai.CaptureConfig{Key: key, KeyID: p.CaptureKeyID, MaxBytes: 65536, RetainBytes: 65536, SegmentBytes: 16384, FailureTimeout: duration(p.DatabaseTimeout)}}
	v, e := application.NewM1Revalidation(runtime.Transactions, create, asset, cfg)
	if e != nil {
		return e
	}
	if *phase == "review" || *phase == "amend-budget" {
		raw, e := protectedFile(*evidence)
		if e != nil {
			return e
		}
		digest := application.M1ValidationSHA(raw)
		if *phase == "review" {
			e = v.Review(ctx, *sha, digest, true)
		} else {
			e = v.AmendBudget(ctx, *amendment, digest, 7)
		}
		if e != nil {
			return e
		}
		fmt.Println("Immutable validation authorization recorded.")
		return nil
	}
	var result application.M1ValidationResult
	if *phase == "image" {
		result, e = v.Image(ctx)
	} else if *phase == "video" {
		result, e = v.Video(ctx)
	} else {
		result, e = v.Compose(ctx, media.CompositionRenderConfig{Directory: filepath.Join(*directory, "composition"), Image: p.MediaImage, Timeout: duration(p.CompositionTimeout), MaxInputBytes: 256 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 64 << 20})
	}
	if e != nil {
		return e
	}
	extension := ".png"
	if *phase == "video" || *phase == "compose" {
		extension = ".mp4"
	}
	if e = writeOnce(filepath.Join(*directory, *phase+extension), result.Bytes); e != nil {
		return e
	}
	raw, _ = json.MarshalIndent(result, "", "  ")
	if e = writeOnce(filepath.Join(*directory, *phase+"-result.json"), append(raw, '\n')); e != nil {
		return e
	}

	fmt.Printf("Validation %s saved; %d bytes, %dx%d; no Credits operation.\n", *phase, result.ByteSize, result.Width, result.Height)
	return nil
}
func writeOnce(path string, raw []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(e) {
		old, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		if !bytes.Equal(old, raw) {
			return errors.New("existing validation output differs")
		}
		return nil
	}
	if e != nil {
		return e
	}
	_, e = f.Write(raw)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	return closeErr
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "Validation stopped:", e)
		os.Exit(1)
	}
}
