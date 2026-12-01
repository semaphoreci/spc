package selective

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	gabs "github.com/Jeffail/gabs/v2"
	"github.com/semaphoreci/spc/pkg/pipelines"
)

// pipelineIndex is a read-only view of the pipeline's blocks, jobs and
// dependency graph, built before anything is changed.
type pipelineIndex struct {
	blocks   []*gabs.Container
	names    []string
	byName   map[string][]int
	jobs     [][]*gabs.Container
	jobNames [][]string
	parents  [][]int
}

func newIndex(ppl *pipelines.Pipeline) (*pipelineIndex, error) {
	blocks := ppl.Blocks()
	if len(blocks) == 0 {
		return nil, errors.New("the pipeline has no blocks")
	}

	idx := &pipelineIndex{blocks: blocks, byName: map[string][]int{}}

	for b, block := range blocks {
		name := stringAt(block, "name")
		idx.names = append(idx.names, name)
		idx.byName[name] = append(idx.byName[name], b)

		jobs := block.Search("task", "jobs").Children()
		idx.jobs = append(idx.jobs, jobs)
		idx.jobNames = append(idx.jobNames, jobNames(jobs))
	}

	idx.parents = idx.buildParents()

	return idx, nil
}

// buildParents returns the direct dependencies of each block. A pipeline that
// declares no dependencies anywhere runs its blocks in sequence, so each block
// depends on the one before it.
func (idx *pipelineIndex) buildParents() [][]int {
	parents := make([][]int, len(idx.blocks))

	if !idx.declaresDependencies() {
		for b := 1; b < len(idx.blocks); b++ {
			parents[b] = []int{b - 1}
		}

		return parents
	}

	for b, block := range idx.blocks {
		for _, dep := range block.Search("dependencies").Children() {
			name, _ := dep.Data().(string)
			parents[b] = append(parents[b], idx.byName[name]...)
		}
	}

	return parents
}

func (idx *pipelineIndex) declaresDependencies() bool {
	for _, block := range idx.blocks {
		if block.Exists("dependencies") {
			return true
		}
	}

	return false
}

// ancestors returns every block that b transitively depends on.
func (idx *pipelineIndex) ancestors(b int) []int {
	seen := make([]bool, len(idx.blocks))
	stack := append([]int{}, idx.parents[b]...)
	result := []int{}

	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if seen[current] {
			continue
		}

		seen[current] = true
		result = append(result, current)
		stack = append(stack, idx.parents[current]...)
	}

	return result
}

func (idx *pipelineIndex) jobsNamed(b int, name string) []int {
	result := []int{}

	for j, jobName := range idx.jobNames[b] {
		if jobName == name {
			result = append(result, j)
		}
	}

	return result
}

func (idx *pipelineIndex) jobsMatching(b int, pattern *regexp.Regexp) []int {
	result := []int{}

	for j, jobName := range idx.jobNames[b] {
		if pattern.MatchString(jobName) {
			result = append(result, j)
		}
	}

	return result
}

// blockPath and jobList name a block and its jobs in messages.
func (idx *pipelineIndex) blockPath(b int) string {
	return strconv.Quote(idx.names[b])
}

func (idx *pipelineIndex) jobList(b int) string {
	quoted := []string{}
	for _, name := range idx.jobNames[b] {
		quoted = append(quoted, strconv.Quote(name))
	}

	return strings.Join(quoted, ", ")
}

func jobNames(jobs []*gabs.Container) []string {
	names := []string{}
	for _, job := range jobs {
		names = append(names, stringAt(job, "name"))
	}

	return names
}

func stringAt(container *gabs.Container, path ...string) string {
	value, _ := container.Search(path...).Data().(string)

	return value
}
