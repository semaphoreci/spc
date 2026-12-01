package selective

import (
	"fmt"
	"sort"
)

// blockSelection is what a selected block keeps. target is true for blocks
// named in targets (T); blocks only matched by include rules (I) keep their
// compiled run conditions.
type blockSelection struct {
	target  bool
	allJobs bool
	jobs    map[int]bool
}

type resolvedTarget struct {
	target Target
	block  int
	job    int
}

// plan is the validated outcome of a selection against one pipeline. Building
// it changes nothing, so a failed validation leaves the pipeline untouched.
type plan struct {
	idx      *pipelineIndex
	selected map[int]*blockSelection
	targets  []resolvedTarget
	kept     []bool
	forced   []bool
	notes    []string
}

func newPlan(idx *pipelineIndex, sel *Selection) (*plan, error) {
	p := &plan{
		idx:      idx,
		selected: map[int]*blockSelection{},
		kept:     make([]bool, len(idx.blocks)),
		forced:   make([]bool, len(idx.blocks)),
	}

	probs := &problems{}
	checkSelection(sel, probs)

	for i, target := range sel.Targets {
		p.resolveTarget(targetLabel(i, target), target, probs)
	}

	for i, rule := range sel.Include {
		p.resolveInclude(i, rule, probs)
	}

	if err := probs.err(); err != nil {
		return nil, err
	}

	p.markKeptAndForced()

	return p, nil
}

// selectedBlocks returns the selected block indexes in pipeline order.
func (p *plan) selectedBlocks() []int {
	result := []int{}
	for b := range p.selected {
		result = append(result, b)
	}

	sort.Ints(result)

	return result
}

func (p *plan) selectBlock(b int) *blockSelection {
	if p.selected[b] == nil {
		p.selected[b] = &blockSelection{jobs: map[int]bool{}}
	}

	return p.selected[b]
}

func (p *plan) resolveTarget(where string, target Target, probs *problems) {
	b, ok := p.findBlock(where, target.Block, probs)
	if !ok {
		return
	}

	j, ok := p.findJob(where, b, target.Job, probs)
	if !ok {
		return
	}

	if target.Parallelism != nil && p.idx.jobs[b][j].Exists("matrix") {
		probs.add("%s: the job uses matrix, so parallelism can't be set; remove parallelism from the target", where)
	}

	selection := p.selectBlock(b)
	selection.target = true
	selection.jobs[j] = true
	p.keepWithJobs(where, b, target.WithJobs, probs)
	p.targets = append(p.targets, resolvedTarget{target: target, block: b, job: j})
}

func (p *plan) keepWithJobs(where string, b int, names []string, probs *problems) {
	selection := p.selectBlock(b)

	for _, name := range names {
		matches := p.idx.jobsNamed(b, name)
		if len(matches) == 0 {
			probs.add("%s: with_jobs entry %q is not a job in block %s; its jobs are: %s",
				where, name, p.idx.blockPath(b), p.idx.jobList(b))
		}

		for _, k := range matches {
			selection.jobs[k] = true
		}
	}
}

func (p *plan) findBlock(where string, name string, probs *problems) (int, bool) {
	matches := p.idx.byName[name]

	switch len(matches) {
	case 1:
		return matches[0], true
	case 0:
		probs.add("%s: block %q is not in the pipeline%s", where, name, suggestion(name, p.idx.names))
	default:
		probs.add("%s: block name %q is not unique (%d blocks have it)", where, name, len(matches))
	}

	return 0, false
}

func (p *plan) findJob(where string, b int, name string, probs *problems) (int, bool) {
	matches := p.idx.jobsNamed(b, name)

	switch len(matches) {
	case 1:
		return matches[0], true
	case 0:
		probs.add("%s: job %q is not in block %s; its jobs are: %s",
			where, name, p.idx.blockPath(b), p.idx.jobList(b))
	default:
		probs.add("%s: job name %q is not unique in block %s (%d jobs have it)",
			where, name, p.idx.blockPath(b), len(matches))
	}

	return 0, false
}

// resolveInclude selects every block whose name matches the rule. With a job
// pattern, only blocks with at least one matching job count as matched.
func (p *plan) resolveInclude(i int, rule IncludeRule, probs *problems) {
	blockPattern := compileGlob(rule.Block)
	matched := false

	for b, name := range p.idx.names {
		if blockPattern.MatchString(name) && p.includeBlock(b, rule) {
			matched = true
		}
	}

	if !matched {
		probs.add("include[%d] %s matches nothing in the pipeline", i, describeRule(rule))
	}
}

func (p *plan) includeBlock(b int, rule IncludeRule) bool {
	if rule.Job == "" {
		p.selectBlock(b).allJobs = true

		return true
	}

	jobs := p.idx.jobsMatching(b, compileGlob(rule.Job))
	if len(jobs) == 0 {
		return false
	}

	selection := p.selectBlock(b)
	for _, j := range jobs {
		selection.jobs[j] = true
	}

	return true
}

// markKeptAndForced computes the kept blocks (selected blocks and all their
// ancestors) and the forced ones: ancestors of a target block that the
// compiled conditions would have skipped. Without forcing, those ancestors
// would likely be skipped too, and the target would run without its setup.
// Included blocks never force anything: they run only where a full run would.
func (p *plan) markKeptAndForced() {
	for _, b := range p.selectedBlocks() {
		ancestors := p.idx.ancestors(b)
		forcing := p.selected[b].target && wouldSkip(p.idx.blocks[b])

		p.kept[b] = true

		for _, a := range ancestors {
			p.kept[a] = true
			p.forced[a] = p.forced[a] || forcing
		}

		if p.selected[b].target && !forcing && len(ancestors) > 0 {
			p.noteUnresolvedCondition(b)
		}
	}
}

// roleOf says how block b is treated; an empty role means it is skipped.
// A forced ancestor of a target loses its conditions even when an include
// rule also matched it, so that the target's setup runs.
func (p *plan) roleOf(b int) string {
	selection := p.selected[b]

	switch {
	case selection != nil && selection.target:
		return RoleTarget
	case selection != nil && p.forced[b]:
		return RoleForcedIncluded
	case selection != nil:
		return RoleIncluded
	case p.forced[b]:
		return RoleForcedSetup
	case p.kept[b]:
		return RoleSetup
	default:
		return ""
	}
}

func (p *plan) noteUnresolvedCondition(b int) {
	condition, unresolved := unresolvedCondition(p.idx.blocks[b])
	if !unresolved {
		return
	}

	p.notes = append(p.notes, fmt.Sprintf(
		"block %s has a condition that isn't a literal after compilation (%s); "+
			"it now always runs, but the blocks it depends on keep their own conditions",
		p.idx.blockPath(b), condition))
}

func describeRule(rule IncludeRule) string {
	if rule.Job == "" {
		return fmt.Sprintf("{block: %q}", rule.Block)
	}

	return fmt.Sprintf("{block: %q, job: %q}", rule.Block, rule.Job)
}
