package main

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

//go:embed VERSION
var versionsDatei string

var version = strings.TrimSpace(versionsDatei)

// produktName ist der sichtbare Name in Befehlszeile, Oberfläche und Supportangaben.
const produktName = "Riegel"

// Diese Werte werden von GitHub Actions bzw. build.sh beim Bauen gesetzt.
// Ohne Nachweis wird ein Build ausdrücklich als unbekannt ausgewiesen.
var buildCommit = "unbekannt"
var buildTime = "unbekannt"
var buildState = "unbekannt"

type BuildInfo struct {
	Product     string `json:"produkt"`
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	Zeitpunkt   string `json:"zeitpunkt"`
	Arbeitsbaum string `json:"arbeitsbaum"`
}

func buildInformation() BuildInfo {
	info, _ := debug.ReadBuildInfo()
	return ermittleBuild(buildCommit, buildTime, buildState, info)
}

func ermittleBuild(commit, zeit, stand string, info *debug.BuildInfo) BuildInfo {
	if info != nil {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				if commit == "unbekannt" {
					commit = s.Value
				}
			case "vcs.time":
				if zeit == "unbekannt" {
					zeit = s.Value
				}
			case "vcs.modified":
				if stand == "unbekannt" {
					if s.Value == "false" {
						stand = "sauber"
					} else if s.Value == "true" {
						stand = "geaendert"
					}
				}
			}
		}
	}
	return BuildInfo{Product: produktName, Version: version, Commit: commit, Zeitpunkt: zeit, Arbeitsbaum: stand}
}
