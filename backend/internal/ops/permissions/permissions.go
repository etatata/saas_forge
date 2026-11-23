package permissions

const CreditsRead = "credits.read"
const CreditsAdjust = "credits.adjust"

const TaskInputManage = "task_input.manage"

const TicketRead = "ops_ticket.read"
const TicketManage = "ops_ticket.manage"
const TicketAttribute = "ops_ticket.attribute"

func All() []string {
	return []string{CreditsRead, CreditsAdjust, TaskInputManage, TicketRead, TicketManage, TicketAttribute}
}
