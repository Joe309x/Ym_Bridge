package main

// Single source of truth for the app identity. The About page, the
// update checker and update.json all read these values; bump Version
// here (and in update.json) for every release.
const (
	Version           = "2.3.0"
	AppName           = "Ym_Bridge"
	DeveloperName     = "Youssef Malak"
	LicenseName       = "MIT"
	RepoURL           = "https://github.com/Joe309x/Ym_Bridge"
	UpdateManifestURL = "https://raw.githubusercontent.com/Joe309x/Ym_Bridge/main/update.json"
)
