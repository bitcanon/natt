package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/storage"
)

func newGenerateCommand(configFile *string) *cobra.Command {
	generate := &cobra.Command{
		Use: "generate", Short: "Generate configuration files", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var force bool
	demo := &cobra.Command{
		Use: "exampleconfig [name]", Short: "Save a demo configuration with users, projects, tags and tasks to flash",
		Long: "Save a demo configuration to flash:<name>.config (default: demo) without changing the\n" +
			"startup-config. Every demo account uses the password \"" + initialAdminPassword + "\". Load it in a local shell with\n" +
			"\"copy flash:demo.config running-config\", then change the admin password and save before\n" +
			"starting SSH. Change or remove the other demo passwords before exposing the server.",
		Aliases: []string{"example-config"}, Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "demo"
			if len(args) == 1 {
				name = strings.TrimSuffix(args[0], ".config")
			}
			paths, err := config.UserPaths()
			if err != nil {
				return err
			}
			settings, err := loadCLISettings(paths, *configFile, cmd)
			if err != nil {
				return err
			}
			cfg, err := demoConfig(time.Now())
			if err != nil {
				return err
			}
			if err := (storage.Flash{Directory: settings.flash}).Save(name, cfg, force); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Saved flash:%[1]s.config (not yet active).\n"+
				"In a local shell: copy flash:%[1]s.config running-config\n"+
				"Then change the admin password and save before starting SSH.\n"+
				"Change or remove the other demo passwords before exposing the server.\n", name)
			return nil
		},
	}
	demo.Flags().BoolVar(&force, "force", false, "Overwrite an existing file")
	generate.AddCommand(demo)
	return generate
}

// demoConfig builds a sample environment; dates are relative to now.
func demoConfig(now time.Time) (model.Config, error) {
	hash, err := auth.HashPassword(initialAdminPassword)
	if err != nil {
		return model.Config{}, fmt.Errorf("hash demo password: %w", err)
	}
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format("2006-01-02") }

	cfg := model.Default()
	cfg.Version = appVersion()
	cfg.Theme = "flash:themes/natt.theme"

	users := []struct {
		name   string
		priv   model.Privilege
		groups []string
	}{
		{"admin", model.PrivilegeAdmin, nil},
		{"anna", model.PrivilegeUser, []string{"WEB-TEAM"}},
		{"bjorn", model.PrivilegeUser, []string{"WEB-TEAM", "HOME-TEAM"}},
		{"clara", model.PrivilegeUser, []string{"HOME-TEAM"}},
		{"dave", model.PrivilegeReadOnly, []string{"EVERYTHING-RO"}},
	}
	for _, u := range users {
		cfg.Users = append(cfg.Users, model.User{
			Name: u.name, Privilege: u.priv, PasswordHash: hash, AccessGroups: u.groups,
			Email: u.name + "@example.com",
		})
	}

	permit := func(seq int, project string, readOnly bool) model.AccessEntry {
		return model.AccessEntry{Seq: seq, Permit: true, Project: project, ReadOnly: readOnly}
	}
	cfg.AccessLists = []model.AccessList{
		{Name: "WEB-TEAM", Remark: "Web developers", Entries: []model.AccessEntry{
			permit(10, "website", false), permit(20, "mobile-app", false), permit(30, "homelab", true)}},
		{Name: "HOME-TEAM", Remark: "Home and personal", Entries: []model.AccessEntry{
			permit(10, "homelab", false), permit(20, "garden", false), {Seq: 30, Project: "secret"}}},
		{Name: "EVERYTHING-RO", Remark: "Read-only observer", Entries: []model.AccessEntry{
			permit(10, model.AnyProject, true)}},
	}

	const (
		low, normal, high    = model.PriorityLow, model.PriorityNormal, model.PriorityHigh
		pending, doing, done = model.TaskPending, model.TaskInProgress, model.TaskCompleted
	)
	cfg.Projects = []model.Project{
		{Name: "website", Description: "Company website relaunch", Status: model.ProjectActive, Color: "blue", Owner: "anna", Priority: high, Due: day(30), URL: "https://example.com/website"},
		{Name: "mobile-app", Description: "Cross-platform mobile app", Status: model.ProjectActive, Color: "magenta", Owner: "bjorn", Priority: normal, Due: day(90)},
		{Name: "homelab", Description: "Home server and network", Status: model.ProjectActive, Color: "green", Owner: "clara", Priority: low},
		{Name: "garden", Description: "Spring garden plan", Status: model.ProjectActive, Color: "yellow", Owner: "clara", Priority: normal, Due: day(14)},
		{Name: "old-blog", Description: "Migrated legacy blog", Status: model.ProjectCompleted, Color: "cyan", Owner: "anna", Priority: low},
		{Name: "secret", Description: "Admin-only planning", Status: model.ProjectArchived, Color: "red", Owner: "admin", Priority: high},
	}
	cfg.Tags = []model.Tag{
		{Name: "bug", Description: "Something is broken"}, {Name: "feature", Description: "New functionality"},
		{Name: "docs", Description: "Documentation"}, {Name: "urgent", Description: "Needs attention now"},
		{Name: "design", Description: "UI and UX work"}, {Name: "infra", Description: "Infrastructure"},
		{Name: "security", Description: "Security related"}, {Name: "chore", Description: "Routine maintenance"},
	}

	type t = model.Task
	tasks := []struct {
		task t
		due  int
	}{
		{t{Title: "Design new homepage", Status: done, Priority: high, Owner: "anna", Assignee: "anna", Project: "website", Tags: []string{"design", "feature"}, TicketID: "WEB-101", Notes: []string{"Approved by marketing."}}, -10},
		{t{Title: "Implement responsive navigation", Status: doing, Priority: high, Owner: "anna", Assignee: "bjorn", Project: "website", Tags: []string{"feature"}, TicketID: "WEB-102", Notes: []string{"Mobile menu done.", "Tablet breakpoint pending."}}, 5},
		{t{Title: "Fix broken contact form", Status: pending, Priority: high, Owner: "anna", Assignee: "anna", Project: "website", Tags: []string{"bug", "urgent"}, TicketID: "WEB-103"}, -2},
		{t{Title: "Write content style guide", Status: pending, Priority: low, Owner: "anna", Project: "website", Tags: []string{"docs"}}, 20},
		{t{Title: "Run accessibility audit", Status: pending, Priority: normal, Owner: "bjorn", Assignee: "anna", Project: "website", Tags: []string{"design", "security"}, URL: "https://www.w3.org/WAI/", TicketID: "WEB-105"}, 12},
		{t{Title: "Set up CI pipeline", Status: done, Priority: normal, Owner: "bjorn", Assignee: "bjorn", Project: "mobile-app", Tags: []string{"infra"}, TicketID: "APP-11"}, -20},
		{t{Title: "Login screen", Status: doing, Priority: high, Owner: "bjorn", Assignee: "anna", Project: "mobile-app", Tags: []string{"feature"}, TicketID: "APP-14", Notes: []string{"Waiting for API keys."}}, 7},
		{t{Title: "Crash on startup (Android 12)", Status: pending, Priority: high, Owner: "bjorn", Assignee: "bjorn", Project: "mobile-app", Tags: []string{"bug", "urgent"}, TicketID: "APP-19"}, 1},
		{t{Title: "Push notification prototype", Status: pending, Priority: normal, Owner: "bjorn", Project: "mobile-app", Tags: []string{"feature"}}, 45},
		{t{Title: "Replace failing NAS disk", Status: doing, Priority: high, Owner: "clara", Assignee: "clara", Project: "homelab", Tags: []string{"infra", "urgent"}, Notes: []string{"Replacement ordered."}}, 0},
		{t{Title: "Update router firmware", Status: pending, Priority: normal, Owner: "clara", Assignee: "bjorn", Project: "homelab", Tags: []string{"security", "chore"}}, 3},
		{t{Title: "Document network layout", Status: pending, Priority: low, Owner: "clara", Project: "homelab", Tags: []string{"docs"}}, 0},
		{t{Title: "Set up weekly backups", Status: done, Priority: normal, Owner: "clara", Assignee: "clara", Project: "homelab", Tags: []string{"infra", "chore"}}, -7},
		{t{Title: "Order tomato seedlings", Status: done, Priority: normal, Owner: "clara", Assignee: "clara", Project: "garden", Tags: []string{"chore"}}, -3},
		{t{Title: "Build raised beds", Status: doing, Priority: normal, Owner: "clara", Assignee: "bjorn", Project: "garden", Tags: []string{"chore"}}, 10},
		{t{Title: "Plan planting schedule", Status: pending, Priority: low, Owner: "clara", Project: "garden", Tags: []string{"docs"}}, 14},
		{t{Title: "Export old blog posts", Status: done, Priority: low, Owner: "anna", Assignee: "anna", Project: "old-blog", Tags: []string{"chore"}}, -60},
		{t{Title: "Rotate admin credentials", Status: pending, Priority: high, Owner: "admin", Assignee: "admin", Project: "secret", Tags: []string{"security"}}, 2},
		{t{Title: "Renew TLS certificates", Status: pending, Priority: normal, Owner: "admin", Tags: []string{"security", "chore"}}, 15},
		{t{Title: "Review access lists", Status: doing, Priority: normal, Owner: "admin", Assignee: "admin", Tags: []string{"security"}, Notes: []string{"Check the WEB-TEAM list."}}, 0},
		{t{Title: "Clean up old backups", Status: pending, Priority: low, Owner: "admin", Tags: []string{"chore"}}, 0},
	}
	for i, entry := range tasks {
		task := entry.task
		task.ID = i + 1
		task.Due = day(entry.due)
		if task.Status == model.TaskCompleted {
			task.CompletedDate = task.Due
		}
		cfg.Tasks = append(cfg.Tasks, task)
	}
	cfg.NextTaskID = len(cfg.Tasks) + 1
	cfg.Normalize()
	return cfg, nil
}
