package landing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Export file format. FormatVersion changes only when the envelope changes;
// the page inside carries its own schemaVersion and is migrated on import.
const (
	ExportFormat        = "krewire.landing-page"
	ExportFormatVersion = 1
)

// ExportFile is the JSON envelope written by Export and read by Import.
type ExportFile struct {
	Format        string          `json:"format"`
	FormatVersion int             `json:"formatVersion"`
	Exported      time.Time       `json:"exported"`
	Page          json.RawMessage `json:"page"`
}

// Export returns the draft of a page as a versioned JSON file, for copying
// pages between stores.
func (e *Editor) Export(ctx context.Context, tenant, slug string) ([]byte, error) {
	rec, err := e.o.Store.Load(ctx, tenant, slug)
	if err != nil {
		return nil, err
	}
	page, err := json.Marshal(rec.Draft)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(ExportFile{Format: ExportFormat, FormatVersion: ExportFormatVersion, Exported: e.o.Now().UTC(), Page: page}, "", "  ")
}

// DecodeExport reads an export file: it checks the envelope, migrates the
// page to SchemaVersion and validates it strictly against the editor's
// registry. Problems come back as a *ValidationError whose paths point into
// the file ("/page/sections/0/type").
func (e *Editor) DecodeExport(data []byte) (Page, error) {
	var f ExportFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Page{}, invalid("", "json", "not an export file: "+err.Error())
	}
	if f.Format != ExportFormat {
		return Page{}, invalid("/format", "format", fmt.Sprintf("format must be %q", ExportFormat))
	}
	if f.FormatVersion < 1 || f.FormatVersion > ExportFormatVersion {
		return Page{}, invalid("/formatVersion", "format_version", fmt.Sprintf("formatVersion %d is not supported (1..%d)", f.FormatVersion, ExportFormatVersion))
	}
	p, err := Decode(f.Page)
	if err != nil {
		return Page{}, invalid("/page", "decode", err.Error())
	}
	clean, err := e.Check(p)
	var ve *ValidationError
	if errors.As(err, &ve) {
		for i := range ve.Errors {
			ve.Errors[i].Path = "/page" + ve.Errors[i].Path
		}
	}
	return clean, err
}

func invalid(path, rule, msg string) error {
	return &ValidationError{Errors: Errors{{Path: path, Rule: rule, Message: msg}}}
}

// Import replaces the draft of a page with an export file, or creates the
// page (version 0) when it does not exist. An invalid file changes nothing.
// Before overwriting an existing draft it always snapshots it as a backup
// revision. The imported slug is ignored: the page keeps slug.
func (e *Editor) Import(ctx context.Context, a Actor, tenant, slug string, version int64, data []byte) (Record, error) {
	p, err := e.DecodeExport(data)
	if err != nil {
		return Record{}, err
	}
	return e.overwrite(ctx, a, tenant, slug, version, p, ReasonImport)
}

// Reset replaces the draft with a template page ("reset to template"),
// snapshotting the current draft first. The public page is unchanged until
// Publish.
func (e *Editor) Reset(ctx context.Context, a Actor, tenant, slug string, version int64, template Page) (Record, error) {
	return e.overwrite(ctx, a, tenant, slug, version, template, ReasonReset)
}

func (e *Editor) overwrite(ctx context.Context, a Actor, tenant, slug string, version int64, p Page, reason string) (Record, error) {
	if !slugRe.MatchString(slug) {
		return Record{}, invalid("/slug", "invalid_slug", "slug must match "+slugRe.String())
	}
	if version == 0 {
		if _, err := e.o.Store.Load(ctx, tenant, slug); err == nil {
			return Record{}, ErrConflict
		} else if !errors.Is(err, ErrNotFound) {
			return Record{}, err
		}
		return e.commit(ctx, a, Record{Tenant: tenant, Slug: slug}, 0, p, reason, 0, false)
	}
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, err
	}
	return e.commit(ctx, a, rec, version, p, reason, 0, true)
}
