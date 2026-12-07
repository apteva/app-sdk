package sdk

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseManifestUISurface(t *testing.T) {
	raw := []byte(`
schema: apteva-app/v1
name: storage
display_name: Storage
version: 1.0.0
provides:
  ui_surfaces:
    - id: files
      label: Files
      icon: folder
      schema: apteva-native-surface/v1
      entry: /ui/surfaces/files.json
      slots: [mobile.project_app]
`)
	manifest, err := ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Provides.UISurfaces) != 1 || manifest.Provides.UISurfaces[0].ID != "files" {
		t.Fatalf("unexpected surfaces: %#v", manifest.Provides.UISurfaces)
	}

	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"ui_surfaces"`) {
		t.Fatalf("JSON omitted ui_surfaces: %s", encoded)
	}
}

func TestManifestUISurfaceValidation(t *testing.T) {
	valid := UISurface{
		ID: "files", Label: "Files", Icon: "folder",
		Schema: NativeSurfaceSchemaCurrent,
		Entry:  "/ui/surfaces/files.json",
		Slots:  []string{UISurfaceSlotMobileProjectApp},
	}
	tests := []struct {
		name     string
		surfaces []UISurface
		want     string
	}{
		{"duplicate id", []UISurface{valid, valid}, "duplicate id"},
		{"missing label", []UISurface{func() UISurface { v := valid; v.Label = ""; return v }()}, "label required"},
		{"bad schema", []UISurface{func() UISurface { v := valid; v.Schema = "v2"; return v }()}, "unsupported"},
		{"external entry", []UISurface{func() UISurface { v := valid; v.Entry = "https://example.com/files.json"; return v }()}, "under /ui/"},
		{"traversal", []UISurface{func() UISurface { v := valid; v.Entry = "/ui/../secret.json"; return v }()}, "traversal-free"},
		{"encoded traversal", []UISurface{func() UISurface { v := valid; v.Entry = "/ui/%2e%2e/secret.json"; return v }()}, "traversal-free"},
		{"unknown slot", []UISurface{func() UISurface { v := valid; v.Slots = []string{"desktop"}; return v }()}, "unsupported slot"},
		{"duplicate slot", []UISurface{func() UISurface {
			v := valid
			v.Slots = []string{UISurfaceSlotMobileProjectApp, UISurfaceSlotMobileProjectApp}
			return v
		}()}, "duplicate slot"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := &Manifest{Schema: SchemaCurrent, Name: "storage", Version: "1.0.0"}
			manifest.Provides.UISurfaces = test.surfaces
			err := ValidateManifest(manifest)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestManifestWithoutUISurfacesRemainsValid(t *testing.T) {
	manifest := &Manifest{Schema: SchemaCurrent, Name: "legacy", Version: "1.0.0"}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatal(err)
	}
}

func TestManifestParsesGenericSuggestedDashboardContributions(t *testing.T) {
	manifest, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: work-ledger
version: 1.0.0
provides:
  ui_panels:
    - slot: project.page
      label: Work
      icon: list
      entry: /ui/WorkPanel.mjs
      suggested: true
  ui_components:
    - name: overview
      entry: /ui/Overview.mjs
      slots: [dashboard.home]
      label: Current work
      description: Live app-owned work.
      suggested: true
      visibility: project
      dashboard_scopes: [project, global]
      refresh_topics: [task.created, task.updated]
      supported_sizes: [half, full]
      default_size: full
      settings_schema:
        type: object
        properties:
          show_recent:
            type: boolean
            default: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Provides.UIPanels) != 1 || !manifest.Provides.UIPanels[0].Suggested {
		t.Fatalf("panels=%+v", manifest.Provides.UIPanels)
	}
	if len(manifest.Provides.UIComponents) != 1 {
		t.Fatalf("components=%+v", manifest.Provides.UIComponents)
	}
	component := manifest.Provides.UIComponents[0]
	if !component.Suggested || component.Visibility != UIComponentVisibilityProject || len(component.DashboardScopes) != 2 || component.DashboardScopes[1] != UIComponentDashboardScopeGlobal || component.DefaultSize != "full" || len(component.SupportedSizes) != 2 || component.Label != "Current work" {
		t.Fatalf("component=%+v", component)
	}
	if len(component.RefreshTopics) != 2 || component.RefreshTopics[0] != "task.created" {
		t.Fatalf("refresh topics=%+v", component.RefreshTopics)
	}
	if component.SettingsSchema["type"] != "object" {
		t.Fatalf("settings schema=%+v", component.SettingsSchema)
	}
}

func TestManifestAcceptsAttachedBuildContribution(t *testing.T) {
	manifest, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: conversations
version: 1.0.0
provides:
  ui_components:
    - name: agent-conversations
      entry: /ui/AgentConversationsWidget.mjs
      slots: [dashboard.build]
      suggested: true
      visibility: attached
      supported_sizes: [full]
      default_size: full
`))
	if err != nil {
		t.Fatal(err)
	}
	component := manifest.Provides.UIComponents[0]
	if len(component.Slots) != 1 || component.Slots[0] != UIComponentSlotDashboardBuild {
		t.Fatalf("component=%+v", component)
	}
}

func TestManifestRejectsInvalidUIComponentPlacement(t *testing.T) {
	for name, fragment := range map[string]string{
		"unknown slot":                 `slots: [dashboard.unknown]`,
		"unknown visibility":           "slots: [dashboard.home]\n      visibility: everyone",
		"unsupported size":             "slots: [dashboard.home]\n      supported_sizes: [tiny]",
		"default outside supported":    "slots: [dashboard.home]\n      supported_sizes: [half]\n      default_size: full",
		"unsupported default size":     "slots: [dashboard.home]\n      default_size: third",
		"unsupported height":           "slots: [dashboard.home]\n      supported_rows: [1, 4]",
		"duplicate height":             "slots: [dashboard.home]\n      supported_rows: [2, 2]",
		"default height outside":       "slots: [dashboard.home]\n      supported_rows: [1]\n      default_rows: 2",
		"unsupported default height":   "slots: [dashboard.home]\n      default_rows: 5",
		"unsupported dashboard scope":  "slots: [dashboard.home]\n      dashboard_scopes: [workspace]",
		"dashboard scope outside home": "slots: [dashboard.build]\n      dashboard_scopes: [global]",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: widget-test
version: 1.0.0
provides:
  ui_components:
    - name: overview
      entry: /ui/Overview.mjs
      ` + fragment + `
`))
			if err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestManifestParsesNativeDashboardRenderer(t *testing.T) {
	manifest, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: work-ledger
version: 1.0.0
provides:
  ui_components:
    - name: overview
      entry: /ui/Overview.mjs
      slots: [dashboard.home]
      native:
        schema: apteva-native-surface/v1
        entry: /ui/surfaces/overview.json
`))
	if err != nil {
		t.Fatal(err)
	}
	native := manifest.Provides.UIComponents[0].Native
	if native == nil || native.Schema != NativeSurfaceSchemaCurrent || native.Entry != "/ui/surfaces/overview.json" {
		t.Fatalf("native renderer=%+v", native)
	}
	encoded, err := json.Marshal(manifest)
	if err != nil || !strings.Contains(string(encoded), `"native"`) {
		t.Fatalf("JSON omitted native renderer: %s, err=%v", encoded, err)
	}
}

func TestManifestRejectsInvalidNativeDashboardRenderer(t *testing.T) {
	for name, fragment := range map[string]string{
		"wrong slot":     "slots: [chat.message_attachment]",
		"wrong schema":   "slots: [dashboard.home]\n      native:\n        schema: native/v2\n        entry: /ui/surfaces/overview.json",
		"external entry": "slots: [dashboard.home]\n      native:\n        schema: apteva-native-surface/v1\n        entry: https://example.com/overview.json",
		"traversal":      "slots: [dashboard.home]\n      native:\n        schema: apteva-native-surface/v1\n        entry: /ui/../overview.json",
	} {
		t.Run(name, func(t *testing.T) {
			native := "\n      native:\n        schema: apteva-native-surface/v1\n        entry: /ui/surfaces/overview.json"
			if strings.Contains(fragment, "native:") {
				native = ""
			}
			_, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: widget-test
version: 1.0.0
provides:
  ui_components:
    - name: overview
      entry: /ui/Overview.mjs
      ` + fragment + native + `
`))
			if err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestManifestAcceptsQuarterWidgetSizes(t *testing.T) {
	manifest, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: widget-test
version: 1.0.0
provides:
  ui_components:
    - name: overview
      entry: /ui/Overview.mjs
      slots: [dashboard.home]
      supported_sizes: [quarter, half, three-quarter, full]
      default_size: quarter
`))
	if err != nil {
		t.Fatal(err)
	}
	component := manifest.Provides.UIComponents[0]
	if len(component.SupportedSizes) != 4 || component.DefaultSize != "quarter" {
		t.Fatalf("component=%+v", component)
	}
}

func TestManifestAcceptsWidgetRows(t *testing.T) {
	manifest, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: widget-test
version: 1.0.0
provides:
  ui_components:
    - name: revenue
      entry: /ui/Revenue.mjs
      slots: [dashboard.home]
      supported_sizes: [quarter, half]
      default_size: quarter
      supported_rows: [1, 2]
      default_rows: 1
    - name: plain
      entry: /ui/Plain.mjs
      slots: [dashboard.home]
`))
	if err != nil {
		t.Fatal(err)
	}
	revenue, plain := manifest.Provides.UIComponents[0], manifest.Provides.UIComponents[1]
	if len(revenue.SupportedRows) != 2 || revenue.DefaultRows != 1 {
		t.Fatalf("revenue=%+v", revenue)
	}
	if len(plain.SupportedRows) != 0 || plain.DefaultRows != 0 {
		t.Fatalf("plain=%+v", plain)
	}
}
