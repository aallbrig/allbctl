package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/output"
)

// dirtyReasonNames pairs every DirtyReason bit with its name in a document,
// in the order the reasons are listed.
var dirtyReasonNames = []struct {
	reason DirtyReason
	name   string
}{
	{DirtyUncommittedChanges, output.DirtyUncommittedChanges},
	{DirtyUnpushedCommits, output.DirtyUnpushedCommits},
	{DirtyNoUpstream, output.DirtyNoUpstream},
	{DirtyCIFailed, output.DirtyCIFailed},
	{DirtyCIPending, output.DirtyCIPending},
}

// projectsQuery is the selection `status projects` makes with its flags.
type projectsQuery struct {
	// Mode is one of the projectsMode* display modes.
	Mode string
	// Limit caps the repositories listed; 0 means all of them.
	Limit int
}

// srcDirExists reports whether the projects directory is there.
func srcDirExists() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(home, "src"))
	return err == nil && info.IsDir()
}

// gatherProjectsData inspects the repositories under ~/src and selects the
// ones query asks for.
func gatherProjectsData(ctx context.Context, query projectsQuery) output.ProjectsData {
	return projectsData(gatherProjects(ctx), srcDirExists(), query)
}

// projectsData converts an overview. The counts describe every repository
// found; query only decides which of them are listed.
func projectsData(overview projectsOverview, directoryExists bool, query projectsQuery) output.ProjectsData {
	filter := output.FilterAll
	switch query.Mode {
	case projectsModeDirty:
		filter = output.FilterDirty
	case projectsModeClean:
		filter = output.FilterClean
	}

	selected := limitRepos(filterRepos(overview.Repos, query.Mode), query.Limit)
	repositories := make([]output.Repository, 0, len(selected))
	for _, repo := range selected {
		repositories = append(repositories, repositoryData(repo))
	}

	return output.ProjectsData{
		Directory:       srcDirName,
		DirectoryExists: directoryExists,
		Filter:          filter,
		TotalCount:      overview.Total,
		DirtyCount:      countDirtyRepos(overview.Repos),
		Repositories:    repositories,
	}
}

// repositoryData converts one repository.
func repositoryData(repo RepoInfo) output.Repository {
	data := output.Repository{
		Path:             filepath.ToSlash(repo.Path),
		Remote:           output.String(repo.RemoteRepo),
		ModifiedAt:       repo.ModTime.UTC().Format(time.RFC3339),
		Dirty:            repo.Dirty,
		UncommittedFiles: repo.UncommittedFiles,
		UntrackedFiles:   repo.UntrackedFiles,
		UnpushedCommits:  repo.UnpushedCommits,
		CIStatus:         repo.CIStatus,
	}
	if data.CIStatus == "" {
		data.CIStatus = output.CINone
	}

	for _, known := range dirtyReasonNames {
		if repo.DirtyReasons&known.reason != 0 {
			data.DirtyReasons = append(data.DirtyReasons, known.name)
		}
	}
	for _, check := range repo.CIChecks {
		data.CIChecks = append(data.CIChecks, output.CICheck{Name: check.Name, Conclusion: output.String(check.Conclusion)})
	}
	for _, language := range repo.Languages {
		data.Languages = append(data.Languages, output.Language{
			Name: language.Name, SizeBytes: language.Size, Percent: language.Percent,
		})
	}
	if repo.StatusOutput != "" {
		for _, line := range filterStatusLines(strings.Split(repo.StatusOutput, "\n")) {
			data.StatusLines = append(data.StatusLines, strings.TrimSpace(line))
		}
	}
	return data
}
