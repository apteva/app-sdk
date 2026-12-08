package sdk

import (
	"strings"
	"testing"
)

func toolLoadManifest(tools string) []byte {
	return []byte("schema: apteva-app/v1\nname: load-example\nversion: 1.0.0\nruntime:\n  kind: static\n  static_dir: /tmp/load-ui\nprovides:\n  mcp_tools:\n" + tools)
}

func TestToolLoadModeIsParsedAndListed(t *testing.T) {
	m, err := ParseManifest(toolLoadManifest(
		"    - { name: send, load: always, description: Send }\n" +
			"    - { name: export, load: deferred, description: Export }\n" +
			"    - { name: history, description: History }\n"))
	if err != nil {
		t.Fatal(err)
	}
	modes := m.Provides.ToolLoadModes()
	if len(modes) != 2 || modes["send"] != ToolLoadAlways || modes["export"] != ToolLoadDeferred {
		t.Fatalf("modes = %v", modes)
	}

	m, err = ParseManifest(toolLoadManifest("    - { name: history, description: History }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if modes := m.Provides.ToolLoadModes(); modes != nil {
		t.Fatalf("a manifest without load modes lists %v", modes)
	}
}

func TestToolLoadModeIsValidated(t *testing.T) {
	for name, tc := range map[string]struct{ tools, want string }{
		"unknown mode": {
			"    - { name: send, load: eager, description: Send }\n",
			`load "eager" unsupported`,
		},
		"always on an app_only tool": {
			"    - { name: inbox_post, load: always, exposure: app_only, description: Internal }\n",
			"app_only tool is never shown to agents",
		},
		"too many always": {
			"    - { name: a, load: always, description: A }\n" +
				"    - { name: b, load: always, description: B }\n" +
				"    - { name: c, load: always, description: C }\n" +
				"    - { name: d, load: always, description: D }\n",
			"at most 3 tools may declare load: always",
		},
	} {
		_, err := ParseManifest(toolLoadManifest(tc.tools))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, tc.want)
		}
	}

	// Deferred tools are not counted, and three always-loaded tools pass.
	if _, err := ParseManifest(toolLoadManifest(
		"    - { name: a, load: always, description: A }\n" +
			"    - { name: b, load: always, description: B }\n" +
			"    - { name: c, load: always, description: C }\n" +
			"    - { name: d, load: deferred, description: D }\n")); err != nil {
		t.Fatal(err)
	}
}
