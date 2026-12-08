package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/petealeon/tbible/v2/internal/embedded"
	"github.com/petealeon/tbible/v2/internal/library"
	"github.com/petealeon/tbible/v2/internal/packs"
)

func installTranslationPack(t *testing.T, dir, id string) {
	t.Helper()
	var buf bytes.Buffer
	if _, err := packs.Write(&buf, packs.Content{
		Manifest: packs.Manifest{ID: id, Name: id + " translation", Language: "English"},
		Corpus:   embedded.CorpusBytes(),
		Index:    embedded.IndexBytes(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+packs.Extension), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTranslationChangesDeferSearchRebuild(t *testing.T) {
	m := testModel(t)
	dir := t.TempDir()
	installTranslationPack(t, dir, "test")
	m.packLib = library.New(dir)

	m.input.SetValue("shepherd")
	m.rebuild()
	m.input.SetValue("love")

	cmd := m.setPrimary("test")
	if cmd == nil {
		t.Fatal("setPrimary did not schedule a settings save")
	}
	if !m.transDirty {
		t.Fatal("setPrimary did not mark the search view dirty")
	}
	if m.query != "shepherd" {
		t.Fatalf("query = %q before closing; search rebuilt too early", m.query)
	}

	closeCmd := m.closeTrans()
	if closeCmd == nil {
		t.Fatal("closing the picker did not schedule a rebuild")
	}
	updated, _ := m.Update(closeCmd())
	m = updated.(*model)
	if m.query != "love" {
		t.Fatalf("query = %q after closing; search was not rebuilt", m.query)
	}
	if m.transDirty {
		t.Fatal("dirty flag was not cleared after rebuild")
	}
}

func TestParallelLoadsAfterFirstFrame(t *testing.T) {
	m := testModel(t)
	dir := t.TempDir()
	installTranslationPack(t, dir, "one")
	m.packLib = library.New(dir)
	m.parallelIDs = []string{"one"}

	cmd := m.loadParallelCmd()
	if cmd == nil {
		t.Fatal("no command to load the selected parallels")
	}
	if len(m.parallel) != 0 {
		t.Fatal("parallels were opened before the command ran")
	}
	// A selection changed while loading must win over the set in flight.
	m.parallelIDs = []string{}
	updated, _ := m.Update(cmd())
	if len(updated.(*model).parallel) != 0 {
		t.Fatal("a superseded parallel load was applied")
	}

	m.parallelIDs = []string{"one"}
	updated, _ = m.Update(m.loadParallelCmd()())
	loaded := updated.(*model)
	if len(loaded.parallel) != 1 || loaded.parallel[0].id != "one" {
		t.Fatalf("parallel views = %+v after the load landed", loaded.parallel)
	}
}

func TestParallelToggleReusesLoadedViews(t *testing.T) {
	m := testModel(t)
	dir := t.TempDir()
	for _, id := range []string{"one", "two", "three"} {
		installTranslationPack(t, dir, id)
	}
	m.packLib = library.New(dir)

	m.parallelIDs = []string{"one"}
	m.loadParallel()
	first := m.parallel[0].bible

	m.parallelIDs = append(m.parallelIDs, "two")
	m.loadParallel()
	second := m.parallel[1].bible

	m.parallelIDs = append(m.parallelIDs, "three")
	m.loadParallel()
	if len(m.parallel) != 3 {
		t.Fatalf("parallel views = %d", len(m.parallel))
	}
	if m.parallel[0].bible != first || m.parallel[1].bible != second {
		t.Fatal("reloading parallel views dropped already-loaded translations")
	}
}
