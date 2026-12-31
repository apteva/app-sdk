package sdk

import "github.com/apteva/app-sdk/agentsystem"

// ToolEffect decides one tool call before the app sees it: "allow", "ask" or
// "deny". The platform enforces it, because an app cannot hold a call back.
// Deny wins over ask, and ask wins over allow. Rules win over the default. A
// default of "ask" leaves tools that only read alone. A default of "deny"
// covers tools that declare a permission, as Allows does.
func (c *Caller) ToolEffect(tool MCPToolSpec, args map[string]any) (string, error) {
	if c == nil {
		return "allow", nil
	}
	resource := ""
	if tool.Requires != "" {
		var err error
		if resource, err = substituteResource(tool.ResourceFrom, args); err != nil {
			return "", err
		}
	}
	rank := map[string]int{"allow": 1, "ask": 2, "deny": 3}
	effect := ""
	for _, g := range c.Grants {
		match := g.Permission == agentsystem.PermissionTool && (g.Resource == "*" || globMatch(g.Resource, tool.Name))
		if tool.Requires != "" && (g.Permission == tool.Requires || g.Permission == "*") {
			match = match || c.matchResource(tool.Requires, resource, g.Resource)
		}
		if match && rank[g.Effect] > rank[effect] {
			effect = g.Effect
		}
	}
	switch {
	case effect == "deny" || effect == "" && c.DefaultEffect == "deny" && tool.Requires != "":
		return "deny", nil
	case tool.HumanApproval:
		return "ask", nil
	case effect != "":
		return effect, nil
	case c.DefaultEffect == "ask" && !tool.ReadOnly:
		return "ask", nil
	}
	return "allow", nil
}
