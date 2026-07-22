package repository

import "testing"

// This test file lives in package repository (not repository_test) so it
// can exercise resolveSort/escapeLike directly — they're unexported on
// purpose (see task_repository.go's comment on allowedSortColumns: they're
// a last line of defense, not part of the repository's public contract),
// but the SQL-injection-prevention behavior they implement is exactly the
// kind of logic that deserves a direct, fast, no-database-required test
// rather than only being exercised indirectly through ListByUser.

func TestResolveSort_WhitelistedColumn(t *testing.T) {
	cases := []struct {
		name     string
		filter   TaskListFilter
		expected string
	}{
		{"default when empty", TaskListFilter{}, "created_at DESC"},
		{"title ascending", TaskListFilter{SortBy: "title", Order: "asc"}, "title ASC"},
		{"title case-insensitive order", TaskListFilter{SortBy: "title", Order: "ASC"}, "title ASC"},
		{"status descending default order", TaskListFilter{SortBy: "status"}, "status DESC"},
		{"updated_at descending explicit", TaskListFilter{SortBy: "updated_at", Order: "desc"}, "updated_at DESC"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveSort(tc.filter)
			if got != tc.expected {
				t.Errorf("resolveSort(%+v) = %q, want %q", tc.filter, got, tc.expected)
			}
		})
	}
}

// TestResolveSort_RejectsUnknownColumn is the actual SQL-injection defense
// test: any SortBy value that isn't an exact key in allowedSortColumns
// must fall back to the safe default rather than ever reaching a SQL
// string. A real ORDER BY clause cannot parameterize a column identifier,
// so this whitelist-or-default behavior is the only thing standing
// between client input and the query text.
func TestResolveSort_RejectsUnknownColumn(t *testing.T) {
	malicious := []string{
		"title; DROP TABLE tasks;--",
		"created_at, (SELECT 1)",
		"1=1",
		"",
		"TITLE", // whitelist keys are case-sensitive; only the exact lowercase key is trusted
	}

	for _, sortBy := range malicious {
		t.Run(sortBy, func(t *testing.T) {
			got := resolveSort(TaskListFilter{SortBy: sortBy})
			if got != "created_at DESC" {
				t.Errorf("resolveSort with untrusted SortBy %q = %q, want safe default %q", sortBy, got, "created_at DESC")
			}
		})
	}
}

func TestEscapeLike_EscapesWildcards(t *testing.T) {
	cases := map[string]string{
		"50%":        `50\%`,
		"a_b":        `a\_b`,
		`back\slash`: `back\\slash`,
		"plain text": "plain text",
	}

	for input, expected := range cases {
		if got := escapeLike(input); got != expected {
			t.Errorf("escapeLike(%q) = %q, want %q", input, got, expected)
		}
	}
}
