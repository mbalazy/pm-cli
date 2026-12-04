package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/mbalazy/pm-cli/internal/exitcode"
	"github.com/mbalazy/pm-cli/internal/planview"
	"github.com/mbalazy/pm-cli/internal/projectarg"
	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// `pm plan` is the terminal surface of the plan (see internal/storage/plan.go):
// what the user intends to do, placed in windows of time, drawn as a matrix of
// the week - one row per item, one column per day.

const planWhenValues = "today, tomorrow, a weekday (mon..sun, pn..nd), week, next, month, next-month, later, " +
	"YYYY-MM-DD, YYYY-Www, YYYY-MM or @<window name>"

func newPlanCmd(store storage.TaskStore) *cobra.Command {
	var (
		asJSON bool
		all    bool
		week   string
		today  bool
	)
	cmd := &cobra.Command{
		Use:   "plan [project]",
		Short: "The plan of the week as a matrix: items in rows, days in columns - one project or all of them",
		Long: "The plan holds what you INTEND to do, each item placed in a window of time: a day, a week, a month, " +
			"a named window of the project (a sprint), or later. An item is one line and need not be a pm task - " +
			"a ticket, a merge request, a meeting - though it may link one, and then closes itself when that task is done.\n\n" +
			"With no subcommand this draws one week: a row per item, a column per day, then `week` (this week, no day yet) " +
			"and `later` (anything beyond). Marks: ● open, ✓ done, ✗ dropped, ◆ a fixed date. Open items whose window " +
			"ended before this week stand in their own block, `From earlier weeks`, until you move or drop each one - " +
			"nothing moves by itself.\n\n" +
			"Which projects: the named one, else the project of the working directory, else all; --all forces all.\n\n" +
			"Windows accepted wherever a window is asked for: " + planWhenValues + ".",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project := ""
			if !all {
				if len(args) == 0 {
					if flag, _ := cmd.Flags().GetString("project"); flag != "" {
						args = []string{flag}
					}
				}
				if len(args) == 1 {
					slug, err := store.ResolveProject(args[0])
					if err != nil {
						return err
					}
					project = slug
				} else {
					project = projectarg.FromCwd(store)
				}
			}
			res, err := service.PlanList(store, service.PlanListInput{Project: project, Week: week})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSON(out, res)
			}
			if today {
				fmt.Fprint(out, renderPlanToday(res))
				return nil
			}
			opts := planview.Options{Scope: res.Project, Width: 110}
			if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
				if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
					opts.Width = w
				}
				if os.Getenv("NO_COLOR") == "" {
					opts.Style = ansiPlanStyle
				}
			}
			fmt.Fprint(out, planview.Text(planview.Render(res.PlanView, opts)))
			return nil
		},
	}
	cmd.PersistentFlags().StringP("project", "p", "", "project slug (default: detected from cwd)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the week's view as one JSON object (the pm_plan_list shape)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "every active project at once")
	cmd.Flags().StringVarP(&week, "week", "w", "", "which week: next, a day YYYY-MM-DD or an ISO week YYYY-Www (default: this week)")
	cmd.Flags().BoolVar(&today, "today", false, "only today's open items, as a list")
	cmd.AddCommand(
		newPlanAddCmd(store),
		newPlanMoveCmd(store),
		newPlanStatusCmd(store, "done", storage.PlanDone, "Close plan items as done"),
		newPlanStatusCmd(store, "drop", storage.PlanDropped, "Close plan items as dropped - decided not to do"),
		newPlanStatusCmd(store, "reopen", storage.PlanOpen, "Reopen closed plan items"),
		newPlanEditCmd(store),
		newPlanRmCmd(store),
		newPlanWindowCmd(store),
	)
	return cmd
}

// ansiPlanStyle colours the matrix on a terminal.
func ansiPlanStyle(tok planview.Token, s string) string {
	code := ""
	switch tok {
	case planview.Heading:
		code = "1"
	case planview.Project:
		code = "1;36"
	case planview.Dim:
		code = "2"
	case planview.Today:
		code = "1;33"
	case planview.Open:
		code = "1"
	case planview.Done:
		code = "32"
	case planview.Dropped:
		code = "2;31"
	case planview.Date:
		code = "35"
	case planview.Overdue:
		code = "31"
	default:
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func renderPlanToday(res *service.PlanListResult) string {
	var b strings.Builder
	n := 0
	for _, r := range res.Rows {
		if !r.OnDay(res.Today) || r.Status != storage.PlanOpen {
			continue
		}
		n++
		fmt.Fprintf(&b, "%s:%s  %s\n", r.Project, r.ID, r.Title)
	}
	if n == 0 {
		b.WriteString("nothing planned for today\n")
	}
	if c := res.Counts.Overdue; c > 0 {
		fmt.Fprintf(&b, "(%d open from earlier weeks - pm plan)\n", c)
	}
	return b.String()
}

// planTarget splits an item address. "acme:p3" names the project itself;
// a bare "p3" (or "3") takes --project, else the working directory's project.
func planTarget(cmd *cobra.Command, store storage.TaskStore, arg string) (project, id string, err error) {
	if i := strings.LastIndex(arg, ":"); i > 0 {
		slug, err := store.ResolveProject(arg[:i])
		if err != nil {
			return "", "", err
		}
		return slug, arg[i+1:], nil
	}
	slug, err := planProject(cmd, store)
	if err != nil {
		return "", "", err
	}
	return slug, arg, nil
}

func planProject(cmd *cobra.Command, store storage.TaskStore) (string, error) {
	var args []string
	if flag, _ := cmd.Flags().GetString("project"); flag != "" {
		args = []string{flag}
	}
	return projectarg.Slug(store, args)
}

func printPlanItem(cmd *cobra.Command, verb string, r *service.PlanItemResult) {
	title := r.Item.Text
	if title == "" {
		title = r.Item.Task
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s %s:%s  %s  (%s)\n", verb, r.Project, r.Item.ID, title, r.Window)
	if r.Note != "" && r.Note != "removed" {
		fmt.Fprintf(cmd.OutOrStdout(), "note: %s\n", r.Note)
	}
}

func newPlanAddCmd(store storage.TaskStore) *cobra.Command {
	var (
		when string
		task string
		refs []string
		date bool
	)
	cmd := &cobra.Command{
		Use:   "add [text...]",
		Short: "Put an item on the plan (default window: this week)",
		Long: "Adds one item to a project's plan. The text is one line - a ticket, a merge request, a meeting, anything; " +
			"it may be left out when --task names a pm task, whose title is shown then.\n\n" +
			"--when: " + planWhenValues + ". --date marks a fixed point in time (a sprint end, a demo, a day off): " +
			"it needs --when as a day and is never done or overdue.",
		Example: "  pm plan add \"review ACME-253\" --when today\n" +
			"  pm plan add --task acme-12 --when fri\n" +
			"  pm plan add \"sprint ends\" --date --when 2026-12-11\n" +
			"  pm plan add \"decision log screen\" --when \"@Sprint 28\" -p acme",
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, err := planProject(cmd, store)
			if err != nil {
				return err
			}
			kind := ""
			if date {
				kind = storage.PlanDate
			}
			res, err := service.PlanAdd(store, service.PlanAddInput{
				Project: slug, Text: strings.Join(args, " "), When: when, Task: task, Refs: refs, Kind: kind,
			})
			if err != nil {
				return err
			}
			printPlanItem(cmd, "added", res)
			return nil
		},
	}
	cmd.Flags().StringVarP(&when, "when", "w", "", "the window (default: this week)")
	cmd.Flags().StringVarP(&task, "task", "t", "", "a pm task of the project this item stands for")
	cmd.Flags().StringArrayVar(&refs, "ref", nil, "a reference - ticket key, merge request, URL (repeatable)")
	cmd.Flags().BoolVar(&date, "date", false, "a fixed point in time, not something to do")
	return cmd
}

func newPlanMoveCmd(store storage.TaskStore) *cobra.Command {
	return &cobra.Command{
		Use:   "move <item>... <when>",
		Short: "Move plan items to another window (the last argument)",
		Long: "Moves one or more items to the window given LAST: " + planWhenValues + ".\n\n" +
			"An item is addressed as p3 (with --project or inside the project's directory) or as <project>:p3. " +
			"Moving an item later is counted on it; an item pushed on three times is flagged in the matrix.",
		Example: "  pm plan move p3 fri\n  pm plan move acme:p3 acme:p4 next",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			when := args[len(args)-1]
			for _, a := range args[:len(args)-1] {
				slug, id, err := planTarget(cmd, store, a)
				if err != nil {
					return err
				}
				res, err := service.PlanUpdate(store, service.PlanUpdateInput{Project: slug, ID: id, When: &when})
				if err != nil {
					return err
				}
				printPlanItem(cmd, "moved", res)
			}
			return nil
		},
	}
}

func newPlanStatusCmd(store storage.TaskStore, use, status, short string) *cobra.Command {
	verb := map[string]string{storage.PlanDone: "done", storage.PlanDropped: "dropped", storage.PlanOpen: "reopened"}[status]
	return &cobra.Command{
		Use:   use + " <item>...",
		Short: short,
		Long:  short + ". An item is addressed as p3 (with --project or inside the project's directory) or as <project>:p3.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, a := range args {
				slug, id, err := planTarget(cmd, store, a)
				if err != nil {
					return err
				}
				st := status
				res, err := service.PlanUpdate(store, service.PlanUpdateInput{Project: slug, ID: id, Status: &st})
				if err != nil {
					return err
				}
				printPlanItem(cmd, verb, res)
			}
			return nil
		},
	}
}

func newPlanEditCmd(store storage.TaskStore) *cobra.Command {
	var (
		text string
		task string
		refs []string
	)
	cmd := &cobra.Command{
		Use:   "edit <item>",
		Short: "Reword a plan item, link or unlink its pm task, add references",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, id, err := planTarget(cmd, store, args[0])
			if err != nil {
				return err
			}
			in := service.PlanUpdateInput{Project: slug, ID: id, Refs: refs}
			if cmd.Flags().Changed("text") {
				in.Text = &text
			}
			if cmd.Flags().Changed("task") {
				in.Task = &task
			}
			if in.Text == nil && in.Task == nil && len(refs) == 0 {
				return exitcode.With(exitcode.Usage, fmt.Errorf("nothing to change - give --text, --task or --ref"))
			}
			res, err := service.PlanUpdate(store, in)
			if err != nil {
				return err
			}
			printPlanItem(cmd, "changed", res)
			return nil
		},
	}
	cmd.Flags().StringVar(&text, "text", "", "new text")
	cmd.Flags().StringVarP(&task, "task", "t", "", "link a pm task; an empty value unlinks")
	cmd.Flags().StringArrayVar(&refs, "ref", nil, "a reference to add (repeatable)")
	return cmd
}

func newPlanRmCmd(store storage.TaskStore) *cobra.Command {
	return &cobra.Command{
		Use:   "rm <item>...",
		Short: "Delete plan items added by mistake (something planned and not done is `drop`)",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, a := range args {
				slug, id, err := planTarget(cmd, store, a)
				if err != nil {
					return err
				}
				res, err := service.PlanRemove(store, slug, id)
				if err != nil {
					return err
				}
				printPlanItem(cmd, "removed", res)
			}
			return nil
		},
	}
}

func newPlanWindowCmd(store storage.TaskStore) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "window",
		Short: "The project's named windows - sprints, numbered weeks (list, set, rm)",
		Long: "A project may plan in named windows instead of calendar weeks: a sprint, \"Week 4\" of an engagement. " +
			"They live in the project's project.yaml under `plan: windows:` (name, from, to) and can be edited there by hand. " +
			"An item placed in a window (--when \"@Sprint 27\") stands in the `week` column while that window runs, " +
			"under `later` before it, and in `From earlier weeks` once it has ended. A project with no windows plans in " +
			"calendar weeks. With no subcommand this lists the windows.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, err := planProject(cmd, store)
			if err != nil {
				return err
			}
			_, ws, err := service.PlanWindows(store, slug)
			if err != nil {
				return err
			}
			if len(ws) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has no named windows - it plans in calendar weeks\n", slug)
				return nil
			}
			for _, w := range ws {
				fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s\n", w.From, w.To, w.Name)
			}
			return nil
		},
	}
	set := &cobra.Command{
		Use:     "set <name> <from> <to>",
		Short:   "Add a named window, or re-date the one with that name",
		Example: "  pm plan window set \"Sprint 27\" 2026-11-30 2026-12-11 -p acme",
		Args:    cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, err := planProject(cmd, store)
			if err != nil {
				return err
			}
			if _, err := service.PlanWindowSet(store, slug, storage.PlanWindow{Name: args[0], From: args[1], To: args[2]}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: window %q is %s to %s\n", slug, args[0], args[1], args[2])
			return nil
		},
	}
	rm := &cobra.Command{
		Use:   "rm <name>",
		Short: "Remove a named window (items that name it stay, and read as later)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, err := planProject(cmd, store)
			if err != nil {
				return err
			}
			if _, err := service.PlanWindowRemove(store, slug, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: window %q removed\n", slug, args[0])
			return nil
		},
	}
	cmd.AddCommand(set, rm)
	return cmd
}
