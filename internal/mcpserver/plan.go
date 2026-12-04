package mcpserver

import (
	"context"

	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The plan's MCP surface; the semantics live in service.PlanList / PlanAdd /
// PlanUpdate. The descriptions carry the rules an agent needs at the moment it
// writes: the plan of a week is never a task, an item need not be a task, and
// nothing moves by itself.

func registerPlanTools(s *mcp.Server, store storage.TaskStore) {
	// pm_plan_list
	mcp.AddTool(s, &mcp.Tool{
		Name: "pm_plan_list",
		Description: "Read the plan of one week: what the user intends to do, for one project or (no project) for every active project at once. " +
			"`rows` are the items standing in the viewed week - `slot` day (with `day`) or week (in the week, or in a project window running in it, no day yet), open and closed; `later` are the open items beyond it (next week, a month, a future window, no window at all); " +
			"`overdue` are the open items whose window ended before the current week: each one waits for the user's decision - move it or drop it - and nothing is ever moved for them. `counts` sums it up, `windows` names the project window (a sprint) running in the week. " +
			"An item linked to a pm task reads as done once that task is done. pm_context carries today's items and the counts; come here for the week.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in service.PlanListInput) (*mcp.CallToolResult, any, error) {
		return respond(service.PlanList(store, in))
	})

	// pm_plan_add
	mcp.AddTool(s, &mcp.Tool{
		Name: "pm_plan_add",
		Description: "Put one item on a project's plan: something the user intends to do in a window of time - today, a day, this week, next week, a month, a named window of the project (a sprint), or later. " +
			"An item is ONE LINE and need not be a pm task: a ticket, a merge request, a meeting, a call - name it in `text` and put the ticket key or URL in `refs`. Link a pm task with `task` when one exists; never create a task just to plan something. " +
			"The plan of a day or a week ALWAYS goes here, item by item - never into a task's Spec or body. " +
			"`kind: date` marks a fixed point in time (the end of a sprint, a demo, a day off), which stands on its day and is never done or overdue. " +
			"What HAPPENED goes to the timeline (pm_timeline_add) or a task Log, not here.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in service.PlanAddInput) (*mcp.CallToolResult, any, error) {
		return respond(service.PlanAdd(store, in))
	})

	// pm_plan_update
	mcp.AddTool(s, &mcp.Tool{
		Name: "pm_plan_update",
		Description: "Change one plan item in place: close it (`status` done or dropped; open reopens), move it to another window (`when`), reword it, link or unlink a pm task, add refs. " +
			"Moving an item to a later window is counted on it (`moves`) - an item pushed on three times gets a note asking whether it is still a plan. " +
			"Use dropped, not done, for something the user decided not to do. Move or drop an overdue item only on the user's decision - never clear the overdue block on your own.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in service.PlanUpdateInput) (*mcp.CallToolResult, any, error) {
		return respond(service.PlanUpdate(store, in))
	})
}
