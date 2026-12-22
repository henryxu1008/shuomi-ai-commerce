# Image Agent Candidate Release Gate Design

> Historical candidate-release design for the retired manual worker. [#850](https://github.com/henryxu1008/shuomi-ai-commerce/pull/850) retired the old Kubernetes release-principal closure while retaining current canary/static safety checks; [#994](https://github.com/henryxu1008/shuomi-ai-commerce/pull/994) retired the manual/raw worker runtime and declarations. Current organization worker uses `organization-v1` and the existing isolated application canary; see [current worker scope](https://github.com/henryxu1008/shuomi-ai-commerce/blob/06d77e15e920ef827881dddf6a93fcf7617cc352/internal/imageagent/temporal/organization_scope.go#L14-L18). This page does not authorize re-creating the manual deployment, release principal, production promotion workflow, or direct cluster access. Actual deployment and environment acceptance remain separate.

The remaining **Kubernetes** canary manifest and its runner scripts are retired as well. The historical gate below is not a Docker launch step; [building an image](../../../operations/application-image-build.md) does not authorize deployment.

## Goal

Prevent a candidate image-agent Temporal worker from polling or mutating production workflow histories before its compatibility canary succeeds.

## Problem

The original deployment workflow applied and restarted the production `image-agent-manual-v3` worker before running its compatibility canary. A candidate can poll the production queue during that interval; a failed subsequent canary cannot undo a replay, activity, or projection mutation already made by the candidate.

## Decision

The original release workflow proposed two phases (historical evidence only; not executable instructions):

1. **Isolated candidate gate.** Build the candidate image and run the existing side-effect-free compatibility canary on a dedicated candidate queue/deployment. The candidate deployment has no production worker queue binding, no production workflow polling permission, and no route that can execute production histories. Wait for its health and canary success.
2. **Production promotion.** Only after the isolated gate succeeds, apply/restart the production `image-agent-manual-v3` deployment and wait for rollout completion. The existing post-promotion health verification remains, but is no longer the first compatibility check.

The candidate queue is configured as a distinct explicit value, never a naming convention inferred from the production queue. Cleanup removes the candidate deployment after a successful promotion and also on a failed gate without changing the production worker.

## Safety Constraints

- The candidate canary must use the same built image/digest as the later production rollout.
- Candidate workflow execution is side-effect-free and targets only the isolated queue.
- No `kubectl rollout restart` or production deployment patch occurs before the candidate gate reports success.
- A failed candidate gate fails the workflow before production mutation and retains logs/artifacts needed for diagnosis.
- This changes deployment sequencing only; it does not merge, deploy, or change application runtime behavior outside the release workflow.

## Tests and Acceptance

Original release-path checks below are historical where the path was retired. Preserve the current isolated canary and applicable retained guard checks; do not restore retired workflow steps or tests merely to satisfy this page.

Workflow tests or script-level assertions verify that the candidate apply/health/canary steps precede every production deployment apply/restart command, that candidate and production queue values differ, and that a failed candidate path cannot reach production rollout. A dry-run/rendered workflow inspection confirms the candidate image digest equals the promoted production image digest.
