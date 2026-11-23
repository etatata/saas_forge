package identity

import "testing"

func TestWorkspaceAccountReadViewsCannotChangeAccountState(t *testing.T) {
	s, _ := fixture(t)
	for _, view := range []string{"identity_workspace_accounts", "identity_workspace_admins", "workspace_membership_directory", "workspace_public_spaces"} {
		rows, err := fixtureDB(t, s).Query("SELECT * FROM " + view + " LIMIT 0")
		if err != nil {
			t.Fatalf("read view %s unavailable: %v", view, err)
		}
		if err = rows.Close(); err != nil {
			t.Fatal(err)
		}
	}

	for _, query := range []string{
		"UPDATE identity_workspace_accounts SET status='disabled' WHERE false",
		"UPDATE identity_workspace_admins SET email='changed@example.test' WHERE false",
		"DELETE FROM workspace_membership_directory WHERE false",
		"UPDATE workspace_public_spaces SET name='changed' WHERE false",
	} {
		if _, err := fixtureDB(t, s).Exec(query); err == nil {
			t.Fatalf("cross-domain read view accepted write: %s", query)
		}
	}
}
