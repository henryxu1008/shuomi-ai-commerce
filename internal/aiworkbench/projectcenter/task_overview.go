package projectcenter

type projectTaskReference struct {
	id  string
	ref ReferenceView
}

// One read projection for the list, overview, and task tab. An execution
// result is only complete once the existing step contract says it is applied.
// Explicit references retain their editable slot; implicit rows have no slot.
func projectTasks(view *View, explicit []projectTaskReference, detail bool) {
	type entry struct {
		ref      ReferenceView
		complete bool
	}
	rows := make([]entry, 0, len(explicit))
	index := make(map[string]int, len(explicit))
	for _, task := range explicit {
		if _, exists := index[task.id]; exists {
			continue
		}
		index[task.id] = len(rows)
		rows = append(rows, entry{task.ref, task.ref.TaskState == "COMPLETED"})
	}
	unreadableStep := false
	if view.Execution != nil {
		for _, step := range view.Execution.Steps {
			unreadableStep = unreadableStep || step.taskUnavailable
			if step.taskID == "" {
				continue // No confirmed task yet, or the source could not be read.
			}
			if !ValidID(step.taskID) {
				unreadableStep = true
				continue
			}
			at, exists := index[step.taskID]
			ref := ReferenceView{Kind: "BUSINESS_TASK"}
			if exists {
				ref.SlotID = rows[at].ref.SlotID
			}
			if !step.taskUnavailable && step.TaskHref == "/workbench/ai/tasks/"+step.taskID && step.TaskState != "" {
				ref.Available, ref.TargetID, ref.Title = true, step.taskID, step.Title
				ref.Href, ref.TaskState, ref.ResultHref = step.TaskHref, step.TaskState, step.ResultHref
			}
			item := entry{ref, ref.Available && step.State == "COMPLETE"}
			if !exists {
				index[step.taskID] = len(rows)
				rows = append(rows, item)
			} else {
				rows[at] = item
			}
		}
	}
	view.TaskTotal = len(rows)
	view.TaskSummaryAvailable = !unreadableStep
	for _, row := range rows {
		if !row.ref.Available || row.ref.TaskState == "" {
			view.TaskSummaryAvailable = false
		}
		if row.complete {
			view.TaskCompleted++
		}
		if row.ref.TaskState == "WAITING_CONFIRMATION" {
			view.TaskPending++
		}
		if detail && (row.ref.Available || row.ref.SlotID != "") {
			view.Tasks = append(view.Tasks, row.ref)
		}
	}
	if !view.TaskSummaryAvailable {
		view.TaskCompleted, view.TaskPending = 0, 0
	}
}
