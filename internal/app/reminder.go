package app

import (
	"fmt"

	"dfnotes-go/internal/config"
)

type DocReminderSettings struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"intervalMinutes"`
}

// SnoozeDockReminder snoozes the documentation reminder for the given number of minutes.
func (a *App) SnoozeDockReminder(minutes int) {
	if a.timerService != nil {
		a.timerService.Snooze(minutes)
	}
}

// PauseDocReminder pauses documentation reminders for the current session.
func (a *App) PauseDocReminder() {
	if a.timerService != nil {
		a.timerService.Pause()
	}
}

// ResumeDocReminder resumes documentation reminders after a pause.
func (a *App) ResumeDocReminder() {
	if a.timerService != nil {
		a.timerService.Resume()
	}
}

// IsDocReminderPaused returns whether documentation reminders are currently paused.
func (a *App) IsDocReminderPaused() bool {
	if a.timerService != nil {
		return a.timerService.IsPaused()
	}
	return false
}

// SaveDocReminderSettings validates, saves, and applies new reminder settings.
func (a *App) SaveDocReminderSettings(enabled bool, intervalMinutes int) error {
	if intervalMinutes < 1 {
		return fmt.Errorf("reminder interval must be at least 1 minute")
	}
	if a.identityExists() {
		if err := a.requireLogin(); err != nil {
			return err
		}
	}
	a.cfg.DocReminderEnabled = enabled
	a.cfg.DocReminderIntervalMinutes = intervalMinutes
	if err := config.Save(a.cfg); err != nil {
		return err
	}
	if a.timerService != nil && a.noteService != nil && a.noteService.HasActiveCases() {
		a.timerService.Stop()
		a.timerService.Start()
	}
	return nil
}

// GetDocReminderSettings returns the current documentation reminder settings.
func (a *App) GetDocReminderSettings() DocReminderSettings {
	return DocReminderSettings{
		Enabled:         a.cfg.DocReminderEnabled,
		IntervalMinutes: a.cfg.DocReminderIntervalMinutes,
	}
}
