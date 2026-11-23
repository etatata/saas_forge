// Command system-asset is the only maintenance path for platform system assets
// until the content operations console (task 5.7). It never opens system assets
// to merchants; that stays behind the SYSTEM_ASSETS_ENABLED platform switch.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/assets"
	assetsstore "dianying.local/backend/internal/assets/store"
	"dianying.local/backend/internal/database"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const usage = `Usage:
  system-asset import  -operator REF -file /abs/path.(wav|png|jpg) -name NAME -kind music|sound_effect|image -rights self_owned|synthetic -evidence REF [-browse] [-preview] [-generation marketing]
  system-asset scope   -operator REF -id ASSET_ID [-browse] [-preview] [-generation marketing]
  system-asset archive -operator REF -id ASSET_ID -reason TEXT
  system-asset list`

// openSource opens an absolute, regular, non-symlinked local media file.
func openSource(path string) (*os.File, string, error) {
	if !filepath.IsAbs(path) {
		return nil, "", errors.New("file must be an absolute path")
	}
	contentType := map[string]string{".wav": "audio/wav", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}[strings.ToLower(filepath.Ext(path))]
	if contentType == "" {
		return nil, "", errors.New("only WAV, PNG or JPEG files can be imported")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", errors.New("file must be an existing regular file, not a symlink")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", errors.New("file cannot be opened")
	}
	return f, contentType, nil
}

// operatorRef binds the operator's own reference (ticket or name) to the OS account running the command.
func operatorRef(ref, uid, username string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || !utf8.ValidString(ref) || utf8.RuneCountInString(ref) > 100 || strings.ContainsFunc(ref, unicode.IsControl) {
		return "", errors.New("-operator is required: a ticket or person reference of at most 100 characters")
	}
	return "os:" + uid + ":" + username + "/" + ref, nil
}

func parseScope(browse, preview bool, generation string) (assets.SystemAssetScope, error) {
	scope := assets.SystemAssetScope{Browsable: browse, Previewable: preview, GenerationPurposes: []string{}}
	for _, p := range strings.Split(generation, ",") {
		switch strings.TrimSpace(p) {
		case "":
		case "marketing":
			scope.GenerationPurposes = []string{"marketing"}
		default:
			return scope, errors.New("-generation only accepts marketing")
		}
	}
	return scope, nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	command := os.Args[1]
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	operator := fs.String("operator", "", "ticket or person reference recorded in the audit log")
	file := fs.String("file", "", "absolute path of a local self-owned or synthetic WAV, PNG or JPEG file")
	name := fs.String("name", "", "display name")
	kind := fs.String("kind", "", "music, sound_effect or image")
	rights := fs.String("rights", "", "self_owned or synthetic")
	evidence := fs.String("evidence", "", "rights evidence reference")
	id := fs.String("id", "", "system asset ID")
	reason := fs.String("reason", "", "archive reason")
	browse := fs.Bool("browse", false, "merchants may list the asset")
	preview := fs.Bool("preview", false, "merchants may preview the asset through the authenticated proxy")
	generation := fs.String("generation", "", "generation purposes; only marketing")
	switch command {
	case "import", "scope", "archive", "list":
	default:
		fs.Usage()
		os.Exit(2)
	}
	if err := fs.Parse(os.Args[2:]); err != nil || fs.NArg() != 0 {
		fs.Usage()
		os.Exit(2)
	}
	ref := "os:list"
	if command != "list" {
		current, err := user.Current()
		if err != nil {
			log.Fatal("cannot resolve operator")
		}
		if ref, err = operatorRef(*operator, current.Uid, current.Username); err != nil {
			log.Fatal(err)
		}
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	library, err := assetsstore.OpenSystemLibraryFromEnv(database.NewTxPort(db), nil, ref)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var result any
	switch command {
	case "import":
		scope, err := parseScope(*browse, *preview, *generation)
		if err != nil {
			log.Fatal(err)
		}
		source, contentType, err := openSource(*file)
		if err != nil {
			log.Fatal(err)
		}
		defer source.Close()
		result, err = library.Import(ctx, assets.SystemAssetImport{Name: *name, Kind: *kind, ContentType: contentType, RightsBasis: *rights, EvidenceRef: *evidence, Scope: scope}, source)
		if errors.Is(err, assets.ErrMediaInvalid) {
			log.Fatal("media validation rejected the file; the rejection is audited and nothing was imported")
		}
		if err != nil {
			log.Fatal("import failed; check name, kind, rights basis, evidence reference, local asset settings and the media decoder image")
		}
	case "scope":
		scope, err := parseScope(*browse, *preview, *generation)
		if err != nil {
			log.Fatal(err)
		}
		if result, err = library.UpdateScope(ctx, *id, scope); err != nil {
			log.Fatal("scope update failed; archived assets cannot change and the ID must exist")
		}
	case "archive":
		if result, err = library.Archive(ctx, *id, *reason); err != nil {
			log.Fatal("archive failed; a reason is required and an asset can be archived only once")
		}
	case "list":
		if result, err = library.List(ctx); err != nil {
			log.Fatal("list failed")
		}
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		log.Fatal("result output failed; run list to confirm the current state")
	}
	if command != "list" && !assets.SystemAssetsOpen() {
		log.Print("recorded; system assets stay closed to merchants until SYSTEM_ASSETS_ENABLED=true is separately decided")
	}
}
