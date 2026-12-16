package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ActivityViewAutomation = "automation"

// AutomationOverview is the optional enabled inventory in a summary export.
// Rows can be a subset of Enabled. An empty inventory uses rows: [].
type AutomationOverview struct {
	Enabled int             `json:"enabled"`
	Rows    []AutomationRow `json:"rows"`
}

// An absent count must not turn a partial response into "nothing enabled".
func (a *AutomationOverview) UnmarshalJSON(data []byte) error {
	var wire struct {
		Enabled *int            `json:"enabled"`
		Rows    []AutomationRow `json:"rows"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if wire.Enabled == nil {
		return errors.New("automation enabled count required")
	}
	*a = AutomationOverview{Enabled: *wire.Enabled, Rows: wire.Rows}
	return nil
}

// AutomationRow describes an enabled automation. Use the same opaque IDs as
// the workflow activity contract. A running row represents one selected run.
type AutomationRow struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Trigger     string           `json:"trigger"`
	Steps       []AutomationStep `json:"steps"`
	Running     bool             `json:"running,omitempty"`
	RunID       string           `json:"run_id,omitempty"`
	CurrentStep string           `json:"current_step,omitempty"`
}

// AutomationStep carries display references only. Resolve icons from the
// viewer's authorized inventory. Kind supplies a fallback for local steps.
type AutomationStep struct {
	ID           string `json:"id"`
	Kind         string `json:"kind,omitempty"`
	App          string `json:"app,omitempty"`
	ConnectionID int64  `json:"connection_id,omitempty"`
}

func (a AutomationOverview) Validate() error {
	if a.Rows == nil || len(a.Rows) > AppExportMaxItems || a.Enabled < len(a.Rows) || a.Enabled > 1_000_000_000 {
		return errors.New("automation requires a bounded array of rows within the enabled count")
	}
	ids := make(map[string]bool, len(a.Rows))
	for i, row := range a.Rows {
		if !activityID.MatchString(row.ID) || ids[row.ID] {
			return fmt.Errorf("automation row %d requires a unique activity ID", i)
		}
		ids[row.ID] = true
		if strings.TrimSpace(row.Name) == "" || utf8.RuneCountInString(row.Name) > 160 || strings.IndexFunc(row.Name, unicode.IsControl) >= 0 || !activityName.MatchString(row.Trigger) {
			return fmt.Errorf("automation row %d requires a display name and trigger kind", i)
		}
		if row.Running != (row.RunID != "") || (row.Running && !activityID.MatchString(row.RunID)) {
			return fmt.Errorf("automation row %d requires a run ID only while running", i)
		}
		if row.Steps == nil || len(row.Steps) > AppExportMaxItems {
			return fmt.Errorf("automation row %d requires a bounded steps array", i)
		}
		steps := make(map[string]bool, len(row.Steps))
		for j, step := range row.Steps {
			if !activityID.MatchString(step.ID) || steps[step.ID] {
				return fmt.Errorf("automation row %d step %d requires a unique activity ID", i, j)
			}
			steps[step.ID] = true
			if !step.validTarget() {
				return fmt.Errorf("automation row %d step %d has an invalid display reference", i, j)
			}
		}
		if row.CurrentStep != "" && (!row.Running || !steps[row.CurrentStep]) {
			return fmt.Errorf("automation row %d current step must belong to its active run", i)
		}
	}
	return nil
}

func (s AutomationStep) validTarget() bool {
	if s.Kind != "" && !activityName.MatchString(s.Kind) {
		return false
	}
	if s.App != "" {
		return isSlug(s.App) && s.ConnectionID == 0
	}
	if s.ConnectionID != 0 {
		return s.ConnectionID > 0 && s.ConnectionID <= 9007199254740991
	}
	return s.Kind != ""
}

// AutomationExport selects the same overview as Live team. An explicit
// overview wins when the producer also offers other summary exports.
func (p Provides) AutomationExport() *AppExport {
	if p.ActivityView != ActivityViewAutomation {
		return nil
	}
	var only *AppExport
	count := 0
	for i := range p.Exports {
		e := &p.Exports[i]
		if e.Contract != SummaryExportContract {
			continue
		}
		if e.ID == "overview" {
			return e
		}
		count++
		only = e
	}
	if count != 1 {
		return nil
	}
	return only
}
