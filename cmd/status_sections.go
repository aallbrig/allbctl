package cmd

import (
	"context"
	"fmt"
	"io"
)

// statusSection is one block of `allbctl status` output.
type statusSection struct {
	// Name identifies the section in errors and tests.
	Name string
	// Render gathers the section's data and returns its text, which may be
	// empty. It runs concurrently with every other section, so it must not
	// print and must stop early once ctx is cancelled.
	Render func(ctx context.Context) string
}

// streamSections starts every section's Render at once and writes the
// results to w in the order of sections, each as soon as it and everything
// before it is ready. The output is therefore the same as rendering the
// sections one after another, in the time of the slowest one, and the first
// sections still appear while later ones are being gathered.
//
// It stops waiting, and writes nothing more, once ctx is cancelled.
func streamSections(ctx context.Context, w io.Writer, sections []statusSection) error {
	type pendingSection struct {
		name     string
		rendered <-chan string
	}

	pending := make([]pendingSection, 0, len(sections))
	for _, section := range sections {
		// Buffered, so that a section finishing after a cancellation does
		// not block forever.
		rendered := make(chan string, 1)
		pending = append(pending, pendingSection{name: section.Name, rendered: rendered})
		go func() { rendered <- section.Render(ctx) }()
	}

	for _, section := range pending {
		interrupted := func() error {
			return fmt.Errorf("interrupted before the %s section: %w", section.name, context.Cause(ctx))
		}

		select {
		case text := <-section.rendered:
			// A select with both cases ready picks one at random, so a
			// result can arrive here after cancellation. Check explicitly:
			// once ctx is cancelled nothing more is written, every time.
			if ctx.Err() != nil {
				return interrupted()
			}
			if _, err := io.WriteString(w, text); err != nil {
				return fmt.Errorf("writing the %s section: %w", section.name, err)
			}
		case <-ctx.Done():
			return interrupted()
		}
	}
	return nil
}

// versionQuery names a tool and the version it currently has.
type versionQuery struct {
	Name    string
	Version string
}

// withConcurrentUpdateHints renders text with format, which calls describe
// for every version it shows to append the available update, if any. Each
// of those is a network look-up, so format runs twice: once to learn which
// versions it asks about, and, after all of them have been looked up
// concurrently, once more to produce the text. format must therefore have
// no side effects. A tool without a known version is not looked up.
func withConcurrentUpdateHints(ctx context.Context, format func(describe func(name, version string) string) string) string {
	var queries []versionQuery
	format(func(name, version string) string {
		if version != "" {
			queries = append(queries, versionQuery{Name: name, Version: version})
		}
		return version
	})

	described := mapConcurrently(ctx, statusProbeWorkers, queries, func(ctx context.Context, query versionQuery) string {
		return formatVersionWithUpdate(ctx, query.Name, query.Version)
	})
	hints := make(map[versionQuery]string, len(queries))
	for i, query := range queries {
		hints[query] = described[i]
	}

	return format(func(name, version string) string {
		if hint := hints[versionQuery{Name: name, Version: version}]; hint != "" {
			return hint
		}
		// Not looked up: no version, or the look-ups were cancelled.
		return version
	})
}
