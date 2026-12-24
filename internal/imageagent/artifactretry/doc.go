// Package artifactretry provides bounded retry and backoff for ImageAgent's
// recovery-bundle persistence. The activity owns the error classification.
// Do not use this helper to repeat model, publishing or other external effects.
// Implementations are backed by github.com/cenkalti/backoff/v5.
package artifactretry
