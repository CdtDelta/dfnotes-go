package app

import (
	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/models"
)

// CreateTask creates a new task in a case.
func (a *App) CreateTask(caseID string, title string, description string, evidenceItemID *string) (*models.Task, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return busy2(a.taskService.CreateTask(a.ctx, caseID, title, description, evidenceItemID))
}

// ListTasks returns all tasks for a case with linked block previews.
func (a *App) ListTasks(caseID string) ([]models.Task, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.taskService.ListTasks(a.ctx, caseID)
}

// UpdateTaskStatus changes the status of a task and manages completed_at accordingly.
func (a *App) UpdateTaskStatus(taskID string, status string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.UpdateTaskStatus(a.ctx, taskID, status))
}

// UpdateTask updates the title, description, and evidence item assignment of a task.
func (a *App) UpdateTask(taskID string, title string, description string, evidenceItemID *string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.UpdateTask(a.ctx, taskID, title, description, evidenceItemID))
}

// DeleteTask permanently removes a task and its note links.
func (a *App) DeleteTask(taskID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.DeleteTask(a.ctx, taskID))
}

// LinkNoteToTask creates a link between a task and a committed note block.
func (a *App) LinkNoteToTask(taskID string, blockID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return err
	}
	return busy1(a.taskService.LinkNoteToTask(a.ctx, taskID, blockID))
}

// UnlinkNoteFromTask removes a link between a task and a note block.
func (a *App) UnlinkNoteFromTask(taskID string, blockID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return err
	}
	return busy1(a.taskService.UnlinkNoteFromTask(a.ctx, taskID, blockID))
}

// GetLinkedTasks returns all tasks linked to a given note block.
func (a *App) GetLinkedTasks(blockID string) ([]models.Task, error) {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return nil, err
	}
	return a.taskService.GetLinkedTasks(a.ctx, blockID)
}

// LoadTemplates returns all task templates from the templates config file.
func (a *App) LoadTemplates() ([]config.TaskTemplate, error) {
	tf, err := config.LoadTemplates()
	if err != nil {
		return nil, err
	}
	return tf.Templates, nil
}

// SaveTemplates overwrites the task templates config file with the provided list.
func (a *App) SaveTemplates(templates []config.TaskTemplate) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	return config.SaveTemplates(&config.TemplatesFile{Templates: templates})
}

// GetTemplatePlaceholders returns the {{NAME}} placeholders the named template
// uses, in order of first appearance, so the apply dialog can ask for values.
func (a *App) GetTemplatePlaceholders(templateName string) ([]string, error) {
	tf, err := config.LoadTemplates()
	if err != nil {
		return nil, err
	}
	t, err := tf.Find(templateName)
	if err != nil {
		return nil, err
	}
	return config.ExtractPlaceholders(*t)
}

// ApplyTemplate instantiates all tasks from the named template into the case,
// substituting placeholder values. All tasks are created or none are.
func (a *App) ApplyTemplate(caseID string, templateName string, evidenceItemID *string, values map[string]string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.taskService.ApplyTemplate(a.ctx, caseID, templateName, evidenceItemID, values))
}
