# 0012 A Helm chart for the static part

Status: Proposed (2026-12-22)

## Context

With several users the project includes a gateway and a controller, with their permissions and network rules. Sandboxes come and go.

## Decision

A Helm chart in this repository installs the gateway, the controller and the resource definition. k0s-flux deploys it. The controller creates sandboxes; they are never Helm releases.

## Consequences

- Uninstalling the chart must not remove volumes.
- The tests before the build use plain manifests.
