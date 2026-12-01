package selective

import (
	"regexp"
	"strings"

	gabs "github.com/Jeffail/gabs/v2"
	"github.com/semaphoreci/spc/pkg/pipelines"
)

const (
	parallelismKey = "parallelism"
	envVarsKey     = "env_vars"
)

// Apply validates the selection against the pipeline and, when it is valid,
// rewrites the pipeline in place. When validation fails, it returns a
// *ValidationError and leaves the pipeline unchanged.
func Apply(ppl *pipelines.Pipeline, sel *Selection) (*Result, error) {
	idx, err := newIndex(ppl)
	if err != nil {
		return nil, err
	}

	p, err := newPlan(idx, sel)
	if err != nil {
		return nil, err
	}

	result := &Result{Applied: true, TotalBlocks: len(idx.blocks)}
	result.Warnings = append(append(result.Warnings, sel.notes...), p.notes...)

	p.applyBlocks(result)
	p.applyTargets(result)

	err = applyPipelineSettings(ppl, sel, result)
	if err != nil {
		return nil, err
	}

	return result, nil
}

// applyBlocks rewrites run conditions and job lists, block by block.
func (p *plan) applyBlocks(result *Result) {
	for b, block := range p.idx.blocks {
		role := p.roleOf(b)
		if role == "" {
			skipBlock(block)
			result.SkippedBlocks++

			continue
		}

		if forcesRun(role) {
			clearConditions(block)
		}

		p.filterJobs(b)
		result.Kept = append(result.Kept, p.keptBlock(b, role))
	}
}

func forcesRun(role string) bool {
	return role == RoleTarget || role == RoleForcedIncluded || role == RoleForcedSetup
}

// filterJobs keeps only the chosen jobs of a selected block.
func (p *plan) filterJobs(b int) {
	selection := p.selected[b]
	if selection == nil || selection.allJobs {
		return
	}

	kept := []interface{}{}

	for j, job := range p.idx.jobs[b] {
		if selection.jobs[j] {
			kept = append(kept, job.Data())
		}
	}

	_, _ = p.idx.blocks[b].Set(kept, "task", "jobs")
}

func (p *plan) keptBlock(b int, role string) KeptBlock {
	block := p.idx.blocks[b]
	kept := KeptBlock{Name: p.idx.names[b], Role: role, Condition: describeCondition(block), Expect: expectation(block)}

	for _, job := range block.Search("task", "jobs").Children() {
		kept.Jobs = append(kept.Jobs, stringAt(job, "name"))
	}

	return kept
}

// applyTargets injects test lists and adjusts parallelism on target jobs.
// Job containers share their data with the pipeline, so this works after the
// job lists were filtered.
func (p *plan) applyTargets(result *Result) {
	for _, resolved := range p.targets {
		target := resolved.target
		job := p.idx.jobs[resolved.block][resolved.job]
		change := TargetChange{Block: target.Block, Job: target.Job, Mode: target.Mode}

		if target.Mode == ModeSelected {
			change.EnvVar = target.Env
			change.Format = target.Format
			change.Tests = len(target.Tests)
			change.Value = formatTests(target.Tests, target.Format)
			setJobEnvVar(job, target.Env, change.Value)
		}

		change.ParallelismBefore = job.Search(parallelismKey).Data()
		change.ParallelismAfter = target.Parallelism

		if target.Parallelism == nil {
			deleteKey(job, parallelismKey)
		} else {
			_, _ = job.Set(*target.Parallelism, parallelismKey)
		}

		result.Targets = append(result.Targets, change)
	}
}

func applyPipelineSettings(ppl *pipelines.Pipeline, sel *Selection, result *Result) error {
	result.PromotionsRemoved = len(ppl.Promotions())

	if err := ppl.DeleteField([]string{"promotions"}); err != nil {
		return err
	}

	result.PipelineName = strings.TrimSpace(ppl.Name() + " [" + sel.Label + "]")
	if err := ppl.UpdateField([]string{"name"}, result.PipelineName); err != nil {
		return err
	}

	autoCancel := map[string]interface{}{
		"running": map[string]interface{}{whenKey: literalOn},
	}

	return ppl.UpdateField([]string{"auto_cancel"}, autoCancel)
}

// clearConditions makes a block always run.
func clearConditions(block *gabs.Container) {
	deleteKey(block, runKey)
	deleteKey(block, skipKey)
	deleteKey(block, filtersKey)
}

// skipBlock makes a block show as skipped; skipped counts as passed for the
// blocks that depend on it. filters can't be combined with run, so they go too.
func skipBlock(block *gabs.Container) {
	deleteKey(block, skipKey)
	deleteKey(block, filtersKey)
	_, _ = block.Set(map[string]interface{}{whenKey: literalOff}, runKey)
}

// setJobEnvVar sets a job-level env var, replacing any with the same name.
func setJobEnvVar(job *gabs.Container, name string, value string) {
	envVars := []interface{}{}

	for _, envVar := range job.Search(envVarsKey).Children() {
		if stringAt(envVar, "name") != name {
			envVars = append(envVars, envVar.Data())
		}
	}

	envVars = append(envVars, map[string]interface{}{"name": name, "value": value})
	_, _ = job.Set(envVars, envVarsKey)
}

func formatTests(tests []string, format string) string {
	switch format {
	case FormatNewline:
		return strings.Join(tests, "\n")
	case FormatComma:
		return strings.Join(tests, ",")
	case FormatRegex:
		quoted := []string{}
		for _, test := range tests {
			quoted = append(quoted, regexp.QuoteMeta(test))
		}

		return "^(" + strings.Join(quoted, "|") + ")$"
	default:
		return strings.Join(tests, " ")
	}
}

func deleteKey(container *gabs.Container, key string) {
	if container.Exists(key) {
		_ = container.Delete(key)
	}
}
