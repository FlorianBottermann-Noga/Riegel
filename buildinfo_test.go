package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildInformation(t *testing.T) {
	vcs := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "git-commit"},
		{Key: "vcs.time", Value: "2026-10-05T06:00:56Z"},
		{Key: "vcs.modified", Value: "true"},
	}}
	b := ermittleBuild("unbekannt", "unbekannt", "unbekannt", vcs)
	if b.Commit != "git-commit" || b.Arbeitsbaum != "geaendert" || b.Zeitpunkt != "2026-10-05T06:00:56Z" {
		t.Fatalf("VCS-Metadaten fehlen: %+v", b)
	}
	b = ermittleBuild("ci-commit", "ci-zeit", "sauber", vcs)
	if b.Commit != "ci-commit" || b.Zeitpunkt != "ci-zeit" || b.Arbeitsbaum != "sauber" {
		t.Fatalf("explizite Builddaten überschrieben: %+v", b)
	}
	b = ermittleBuild("unbekannt", "unbekannt", "unbekannt", nil)
	if b.Commit != "unbekannt" || b.Arbeitsbaum != "unbekannt" {
		t.Fatalf("unbekannter Build als geprüft ausgegeben: %+v", b)
	}
	if b.Version != version || version == "" {
		t.Fatalf("Version fehlt: %+v", b)
	}
}

func TestBuildCapabilitiesReflectPackagedFiles(t *testing.T) {
	b := buildInformation()
	if b.Product != produktName {
		t.Fatalf("Produktressourcen und Buildinformation widersprechen sich: %+v", b)
	}
}
