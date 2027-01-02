package agentsystem

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"
)

// PackageKind marks a complete project: the team and its tests, the apps they
// use, and each app's own setup.
const PackageKind = "Project"

// Package never holds credentials, remembered content, conversations or
// database IDs. Connections are named so a person can connect them.
type Package struct {
	APIVersion  string                `json:"apiVersion" yaml:"apiVersion" enum:"agentsystem/v1alpha1"`
	Kind        string                `json:"kind" yaml:"kind" enum:"Project"`
	System      System                `json:"system" yaml:"system"`
	Apps        map[string]PackageApp `json:"apps,omitempty" yaml:"apps,omitempty"`
	Connections []PackageConnection   `json:"connections,omitempty" yaml:"connections,omitempty"`
	// Dashboard is the host's own layout document.
	Dashboard map[string]any `json:"dashboard,omitempty" yaml:"dashboard,omitempty"`
}

// PackageApp is one app the project uses. Data is its own setup and is read
// only by that app. It needs at least Version to be imported.
type PackageApp struct {
	Version  string         `json:"version,omitempty" yaml:"version,omitempty"`
	Settings map[string]any `json:"settings,omitempty" yaml:"settings,omitempty"`
	Data     any            `json:"data,omitempty" yaml:"data,omitempty"`
}
type PackageConnection struct {
	Name    string `json:"name" yaml:"name"`
	Service string `json:"service" yaml:"service"`
}

func (p Package) YAML() (string, error) {
	p.System = p.System.Fold()
	b, e := yaml.Marshal(p)
	return string(b), e
}

// ParsePackage checks the document and the team inside it.
func ParsePackage(data []byte) (Package, error) {
	var p Package
	if e := decodeDocument(data, &p); e != nil {
		return p, e
	}
	if e := p.System.unfold(); e != nil {
		return p, fmt.Errorf("system: %w", e)
	}
	if e := p.System.Validate(); e != nil {
		return p, fmt.Errorf("system: %w", e)
	}
	return p, nil
}

// PackageRequest previews or applies a package. Base and Plan come from the
// approved preview.
type PackageRequest struct {
	Document string `json:"document"`
	// Install adds missing apps from the registry before applying.
	Install bool   `json:"install,omitempty"`
	Base    int    `json:"base,omitempty"`
	Plan    string `json:"plan,omitempty"`
}

type PackageExport struct {
	Package  Package  `json:"package"`
	YAML     string   `json:"yaml"`
	Warnings []string `json:"warnings,omitempty"`
}

// PackagePlan is what an import would do. Problems must be solved first.
type PackagePlan struct {
	Plan
	Apps        []PackageAppPlan        `json:"apps,omitempty"`
	Connections []PackageConnectionPlan `json:"connections,omitempty"`
	Data        []PackageDataChange     `json:"data,omitempty"`
}
type PackageAppPlan struct {
	Name      string `json:"name"`
	Needed    string `json:"needed,omitempty"`
	Installed string `json:"installed,omitempty"`
	Status    string `json:"status"` // ready, missing or outdated
}
type PackageConnectionPlan struct {
	PackageConnection
	Match string `json:"match,omitempty"`
}
type PackageDataChange struct {
	App    string `json:"app"`
	Action string `json:"action"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
}

type PackageResult struct {
	Snapshot
	Data []PackageDataChange `json:"data,omitempty"`
	// Failed lists app parts that were not imported. The team was, and the
	// same package can be imported again.
	Failed map[string]string `json:"failed,omitempty"`
}

func (c Client) ExportPackage(ctx context.Context, project string) (v PackageExport, e error) {
	e = c.call(ctx, project, "/package", nil, &v)
	return
}
func (c Client) PreviewPackage(ctx context.Context, project string, r PackageRequest) (v PackagePlan, e error) {
	e = c.call(ctx, project, "/package/preview", r, &v)
	return
}
func (c Client) ApplyPackage(ctx context.Context, project string, r PackageRequest) (v PackageResult, e error) {
	e = c.call(ctx, project, "/package/apply", r, &v)
	return
}
