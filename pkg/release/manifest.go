// Package release carries the cross-component release manifest that is
// published as components.json next to every GitHub release asset.
//
// MoFRP ships the master, node agent and client from one repository and one
// version tag, but a tag usually only changes some of them. The manifest lets
// each component's updater tell "a new release exists" apart from "this
// component actually changed", so users are not asked to reinstall binaries
// that are byte-for-byte equivalent in behaviour.
package release

import "encoding/json"

// Components records which artifacts received meaningful changes in a release.
type Components struct {
	Master  bool `json:"master"`
	Node    bool `json:"node"`
	Client  bool `json:"client"`
	Desktop bool `json:"desktop"`
}

// Manifest is the components.json payload.
type Manifest struct {
	Version    string     `json:"version"`
	Previous   string     `json:"previous,omitempty"`
	Components Components `json:"components"`
}

// ParseManifest decodes a components.json payload.
func ParseManifest(b []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Changed reports whether the named component changed in this release.
// Unknown component names and a missing manifest default to true: an updater
// must never suppress a real update just because metadata is unavailable.
func (m *Manifest) Changed(component string) bool {
	if m == nil {
		return true
	}
	switch component {
	case "master":
		return m.Components.Master
	case "node":
		return m.Components.Node
	case "client":
		return m.Components.Client
	case "desktop":
		return m.Components.Desktop
	default:
		return true
	}
}
