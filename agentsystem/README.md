# Project definitions

The package exposes a portable `System` model, YAML and JSON validation, and an operator client for Apteva Server. It can parse a file offline. The client requires an authorized operator transport. A normal app token does not confer access to a project's full configuration.

```go
import "github.com/apteva/app-sdk/agentsystem"

// Check shape and references before contacting Server.
definition, err := agentsystem.Parse(data)
if err != nil {
    return err
}
yaml, err := definition.YAML()
if err != nil {
    return err
}

client := agentsystem.Client{BaseURL: origin, HTTP: authenticatedClient}
proposal := agentsystem.Request{Document: yaml}
preview, err := client.Diff(ctx, projectID, proposal)
if err != nil {
    return err
}
// Present preview.Changes, Warnings and Problems for operator review.
// Apply only after approval with an owner-level transport.
```

For an approved preview with no problems, set `proposal.Base = preview.Base` and `proposal.Plan = preview.Plan` before calling `client.Apply(ctx, projectID, proposal)`. For a restore, preview `Request{Restore: revision}` and pass the same revision and approved plan to `client.Restore`. A stale plan requires another review. The SDK refuses HTTP redirects and respects context cancellation.

`system.go` is bundled from the standalone agent-system-spec module. Keep the two files identical until that module is independently available to SDK consumers. The HTTP client belongs to the Apteva adapter.


## Simulations

Use `Client.Scenarios` to load a project revision and `System.ParseScenario` to check standalone YAML or JSON. `Client.SaveScenario` accepts a `ScenarioChange` whose `Base` is the current `TestsVersion`. Tests have their own version, so saving one never outdates the team or an open proposal. `Client.Simulate` starts an asynchronous run. Use `Client.Simulation` for the status, checks and trace, `Client.Simulations` for history, `Client.CancelSimulation` to request cancellation and `Client.CompareSimulations` for a comparison.

`SimulationTopic` is an AppBus notification. Use the authorized project API to read the report. Runs default to `scripted`, a routing check that never starts a model. Both `simulated` and `sandbox` execute real Core instances and require `AllowModels`. Only use synthetic test data.


Use `Scenario.Input` for the first stimulus and `Scenario.Timeline` for subsequent deliveries. `ScenarioInput.Kind` defaults to `message`. For an `app_event` set `Source` to an installed app name and `Topic` to a concrete event name. A matching enabled subscription must exist for the selected agent in this project. The run uses the current subscription rules, even for an older system revision. It uses a private AppBus and never advances the live cursor. Webhooks and integration events begin after provider authentication. API, scheduled and activation inputs simulate the delivery to the agent.

`ScriptStep.AfterInput` and `Observation.AfterInput` count from one. `SimulationRun.Inputs` records the simulated times and interaction IDs. Read the corresponding trace for delivery details. `OneWay` removes the reply requirement. A simulated human decision consumes a pending request and never grants real tool access.

### Unanswered handoffs

The server follows every `request` and `delegate` between agents. When the recipient ends its turn without an answer, the server sends it one `remind` message. If it still does not answer, or it stopped or failed, the requester gets one `notice` and the exchange becomes `StatusUnanswered`. A late reply still completes it. An agent that waits for its own teammate is left alone. Only the server sends these two actions.

A simulation follows the same rules and fails when a teammate stays silent. Set `Substitute.Silent` to test how an agent handles a teammate that never answers. Use an `Observation` with action `remind` or `notice` to check for the message. Its `Agent` is the one that received it.

### Tools

A simulated agent sees the names, descriptions and parameters of its live tools. The server checks arguments against them. A call without a mock fails the run, so a missing mock never looks like a wrong decision. `ToolMock.Responses` answers one tool in several ways, chosen by `Match`. `Pair` checks text with `Contains`, `Equals`, `StartsWith` or `NotContains`, and `ToolCheck.With` checks arguments. `SimulationRun.Outdated` names tools that changed after the run. In a sandbox, apps run as private copies while connections keep answering from mocks. No run uses a real credential.

### Memory

`SimulationRequest.Memory` is `none` by default. `copy` gives the agents a throwaway copy of their live memory, and `SimulationRun.Memory` reports how much they had. Live memory is never written. Both sides of a comparison use the same copy. `Agent.Memory` is only the level.

### Repeats and judging

Model runs vary. A verification repeats each scenario three times unless `Verification.Repetitions` says otherwise, and `RequiredPasses` turns `PassRate` into a count. Critical checks must pass every time. If the reviewing model fails twice, the run ends as `StatusNotJudged` with the agent's own score. `Client.JudgeSimulation` reviews that run again without starting the agents.

Changes to instructions, models, reasoning, mode, memory or the set of agents need a simulated or sandbox verification. See `Behavioral`.

## Project packages

`Package` holds a whole project: the `System`, its apps with versions and plain settings, the connections it needs by name and service, each app's own setup and the dashboard. It never holds credentials, remembered content or database IDs.

```go
out, err := client.ExportPackage(ctx, source)
request := agentsystem.PackageRequest{Document: out.YAML}
plan, err := client.PreviewPackage(ctx, target, request)
// Show plan.Problems, Changes, Data and Warnings to the owner. Then:
request.Base, request.Plan = plan.Base, plan.Plan.Plan
result, err := client.ApplyPackage(ctx, target, request)
```

An import adds to a project and never removes from it. New agents start stopped. Set `Install` on a preview to add missing apps first, which needs a platform administrator. `PackageResult.Failed` lists app parts to retry with the same file. An app takes part by implementing `sdk.ProjectDataApp`.

## Directed messages

Select one agent key or named interface. Use `client.ReceiveTarget(ctx, projectID, key, agentsystem.SystemTarget{Agent: "manager"}, message)` for a direct message. `client.Receive` remains an interface convenience method. `Runtime.Agents` maps project keys to display names. Peer sends, requests and delegations need their own grants. Each scenario input and follow-up carries an explicit destination. 
## Version proposals

Use the operator client with a project-scoped transport. Read `Client.Export` and use its revision as `ProposalInput.Base`. Provide a reason and exactly one of a complete document, a revision to restore, an agent edit or a specialist request.

```go
draft, err := client.Propose(ctx, projectID, agentsystem.ProposalInput{
    Base: current.Revision, Reason: "Delegate file requests to a specialist",
    Create: &agentsystem.CreateSpecialist{
        Parent: "manager", Template: "organizer", Key: "archivist",
    },
})
if err != nil { return err }
_, err = client.TestProposal(ctx, projectID, draft.ID, agentsystem.ProposalAction{
    Version: draft.Version,
})
```

Poll `Client.Proposal` or subscribe to `agentsystem.ProposalTopic` and fetch the current record on change. Each comparison references two ordinary simulation IDs. Inspect each through `Client.Simulation`. Pass the reviewed proposal version to `CancelProposal`, `RejectProposal` or `ApplyProposal`. Testing under an automatic policy may deploy a verified candidate. Set `AllowModels` only with authorization for all paired model runs.

App installations obtain the current base with `ctx.SystemAPI().ProposalBase(ctx, agentKey)`, then call `ctx.SystemAPI().Propose(ctx, input)`. The app needs `platform.instances.write` and an enabled attachment to the edited agent or parent in the current project. Its installer must retain editor access. The project must opt into the requested category. The app receives a receipt and cannot submit entire documents, change policy, launch tests, approve, deploy or roll back with that credential.


## Local fixture observations

An owner-operated client can call `Client.Simulate` with `Mode: "fixture"`, the current project revision, model consent and an inline `driver` scenario. The client owns test resources and must stop them on cancellation. Use `Client.SubmitFixtureEvidence` once for that run, then poll `Client.Simulation` for the verdict. Every probe ID requires a boolean outcome. Supply the observed HTTP code for each status constraint, using zero if no response arrived. Supply total wall milliseconds, turns, tokens and cost across participants. Server reconciles these with its own telemetry. App credentials cannot publish evidence.

### Specialist proposals

Omit the parent’s `creation` override to follow the project policy. Prefer a matching project template or propose original instructions. An explicit override limits the parent to `creation.templates` and enables original roles only with `allow_generated: true`. Set `max_children: 0` to disable specialist proposals for that parent. An override cannot relax project limits. In manual mode only an operator may submit proposals.

Call the existing `Client.Propose` with `ProposalInput.Create` and a parent, unused key and either `Template` or `Instructions`. A generated role uses the parent’s model and starts with no apps unless permitted capabilities are requested. `DelegationInstructions` appends to the parent role when instruction edits are allowed. Use `HandoffMessage` and optional `ExpectedReply` in simulated or sandbox verification to add a normal scenario checking delegation, the specialist’s reply and the final reply. Existing evaluations covering all scenarios include that new case. Generated roles require owner approval. Stop a parent whose instructions change before deploying. New specialists start stopped.
