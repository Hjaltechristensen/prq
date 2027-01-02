package ghcli

import (
	"testing"

	"prq/internal/core"
)

// A null config file or merge queue means the repo does not use it.
func TestParseRepoState(t *testing.T) {
	queued, tools := parseRepoState([]byte(`{"data":{"repository":{"mergeQueue":null,"d0":{"oid":"a"},"d1":null,"r0":null,
		"pullRequests":{"nodes":[{"number":7,"isInMergeQueue":false,"autoMergeRequest":{"enabledAt":"x"}}]}}}}`))
	if want := (core.Tools{Dependabot: true}); tools != want {
		t.Errorf("tools = %+v, want %+v", tools, want)
	}
	if queued[7].label != "AUTO-MERGE" {
		t.Errorf("queued = %v", queued)
	}

	_, tools = parseRepoState([]byte(`{"data":{"repository":{"mergeQueue":{"id":"q"},"r2":{"oid":"b"},"pullRequests":{"nodes":[]}}}}`))
	if want := (core.Tools{Renovate: true, MergeQueue: true}); tools != want {
		t.Errorf("tools = %+v, want %+v", tools, want)
	}
}
