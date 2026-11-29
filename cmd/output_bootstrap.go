package cmd

import (
	"context"
	"regexp"
	"strings"

	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/output"
)

// bootstrapNotConfigured is the failure of `bootstrap status` on a machine
// that is not fully set up; the steps that are missing follow it.
const bootstrapNotConfigured = "machine is not fully configured; not in place"

// ansiEscapePattern matches the colour codes configurations paint their
// reports with.
var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// bootstrapSection is the outcome of validating one top-level bootstrap
// configuration.
type bootstrapSection struct {
	Name string
	// Report is the human-readable output of the validation.
	Report string
	// Failures lists the steps that are not in place.
	Failures []model.StepFailure
}

// inspectBootstrap validates every configuration without changing anything.
func inspectBootstrap(ctx context.Context, configs []model.IMachineConfiguration) []bootstrapSection {
	sections := make([]bootstrapSection, 0, len(configs))
	for _, config := range configs {
		report, err := config.Validate(ctx)
		sections = append(sections, bootstrapSection{
			Name:     config.Name(),
			Report:   report.String(),
			Failures: model.Failures(config.Name(), err),
		})
	}
	return sections
}

// bootstrapFailures collects the steps that are not in place, in order.
func bootstrapFailures(sections []bootstrapSection) []model.StepFailure {
	var failures []model.StepFailure
	for _, section := range sections {
		failures = append(failures, section.Failures...)
	}
	return failures
}

// bootstrapStatusData converts the validation outcome for osName.
func bootstrapStatusData(osName string, sections []bootstrapSection) output.BootstrapStatusData {
	data := output.BootstrapStatusData{Configured: true, OperatingSystem: osName}
	for _, section := range sections {
		sectionData := output.BootstrapSection{
			Name:       section.Name,
			Configured: len(section.Failures) == 0,
			Report:     reportLines(section.Report),
		}
		for _, failure := range section.Failures {
			sectionData.NotInPlace = append(sectionData.NotInPlace, output.BootstrapStep{
				Step:   failure.Step,
				Reason: stripANSI(failure.Err.Error()),
			})
		}
		data.Configured = data.Configured && sectionData.Configured
		data.Sections = append(data.Sections, sectionData)
	}
	return data
}

func stripANSI(text string) string {
	return ansiEscapePattern.ReplaceAllString(text, "")
}

// reportLines splits a report into its non-blank lines, without colour
// codes or surrounding whitespace.
func reportLines(report string) []string {
	var lines []string
	for line := range strings.SplitSeq(stripANSI(report), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
