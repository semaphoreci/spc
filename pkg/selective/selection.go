// Package selective narrows a compiled pipeline to the jobs named in a
// SEM_SELECTION v1 selection, for selective test runs. It only removes or
// narrows what the pipeline already has: it never adds commands or secrets.
//
// The wire format and the transform rules are defined by the selective test
// runs agent contract (Appendix A, "SEM_SELECTION v1"). `spc selective apply`
// is a thin CLI wrapper around ApplyFile.
package selective

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
)

// Target modes.
const (
	ModeSelected = "selected"
	ModeWholeJob = "whole_job"
)

// Test list formats.
const (
	FormatSpace   = "space"
	FormatNewline = "newline"
	FormatComma   = "comma"
	FormatRegex   = "regex"
)

const (
	supportedVersion    = "1"
	defaultLabel        = "selective"
	defaultPipelineFile = "semaphore.yml"
)

var (
	selectionFields = []string{"v", "pipeline_file", "label", "targets", "include"}
	targetFields    = []string{"block", "job", "mode", "tests", "env", "format", "parallelism", "with_jobs"}
	includeFields   = []string{"block", "job"}
)

// Selection is a parsed SEM_SELECTION v1 document.
type Selection struct {
	V            int           `json:"v"`
	PipelineFile string        `json:"pipeline_file,omitempty"`
	Label        string        `json:"label,omitempty"`
	Targets      []Target      `json:"targets"`
	Include      []IncludeRule `json:"include,omitempty"`

	// notes are non-fatal findings from parsing, such as unknown fields.
	notes []string
}

// Target selects one job, either with a list of tests or as a whole.
type Target struct {
	Block       string   `json:"block"`
	Job         string   `json:"job"`
	Mode        string   `json:"mode"`
	Tests       []string `json:"tests,omitempty"`
	Env         string   `json:"env,omitempty"`
	Format      string   `json:"format,omitempty"`
	Parallelism *int     `json:"parallelism,omitempty"`
	WithJobs    []string `json:"with_jobs,omitempty"`
}

// IncludeRule keeps extra blocks or jobs, matched by glob. An empty Job keeps
// the whole block.
type IncludeRule struct {
	Block string `json:"block"`
	Job   string `json:"job,omitempty"`
}

// ParseSelection parses and normalizes a SEM_SELECTION document. It checks the
// version and the JSON shape; checks against the pipeline happen in Apply.
//
// Fields that v1 doesn't define are ignored and reported in the result's
// warnings, so that additive changes to the contract don't break older
// versions of spc.
func ParseSelection(data []byte) (*Selection, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("selection is empty")
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return nil, fmt.Errorf("selection is not a JSON object: %w", err)
	}

	if err := checkVersion(fields["v"]); err != nil {
		return nil, err
	}

	sel := &Selection{}
	if err := json.Unmarshal(trimmed, sel); err != nil {
		return nil, fmt.Errorf("selection does not match the v1 format: %w", err)
	}

	sel.setDefaults()
	sel.notes = unknownFields(fields)

	return sel, nil
}

// AppliesTo reports whether the selection targets the pipeline file at path.
// Only base names are compared.
func (s *Selection) AppliesTo(path string) bool {
	return filepath.Base(s.PipelineFile) == filepath.Base(path)
}

func (s *Selection) setDefaults() {
	if s.Label == "" {
		s.Label = defaultLabel
	}

	if s.PipelineFile == "" {
		s.PipelineFile = defaultPipelineFile
	}

	for i := range s.Targets {
		if s.Targets[i].Format == "" {
			s.Targets[i].Format = FormatSpace
		}
	}
}

func checkVersion(raw json.RawMessage) error {
	if raw == nil {
		return errors.New(`selection has no version; expected "v": 1`)
	}

	if string(bytes.TrimSpace(raw)) != supportedVersion {
		return fmt.Errorf(`unsupported selection version "v": %s; this spc supports "v": 1`, raw)
	}

	return nil
}

func unknownFields(fields map[string]json.RawMessage) []string {
	notes := unknownKeys("", fields, selectionFields)
	notes = append(notes, unknownKeysInList("targets", fields["targets"], targetFields)...)
	notes = append(notes, unknownKeysInList("include", fields["include"], includeFields)...)

	return notes
}

func unknownKeysInList(name string, raw json.RawMessage, known []string) []string {
	var items []map[string]json.RawMessage

	// Shape errors are already reported by the typed decode.
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}

	notes := []string{}
	for i, item := range items {
		notes = append(notes, unknownKeys(fmt.Sprintf("%s[%d].", name, i), item, known)...)
	}

	return notes
}

func unknownKeys(prefix string, fields map[string]json.RawMessage, known []string) []string {
	notes := []string{}

	for key := range fields {
		if !contains(known, key) {
			notes = append(notes, fmt.Sprintf("unknown selection field %q was ignored", prefix+key))
		}
	}

	sort.Strings(notes)

	return notes
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}

	return false
}
