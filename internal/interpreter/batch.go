package interpreter

import "fmt"

// Commit saves the running configuration when it has unsaved changes. Batch
// callers use it so scripted changes need no explicit write memory.
func (s *Session) Commit() (saved bool, err error) {
	defer s.runtime.LockCommands()()
	if !s.runtime.Dirty() {
		return false, nil
	}
	if _, err := s.writeMemory(); err != nil {
		return false, err
	}
	return true, nil
}

// Confirm completes a pending confirmation in a non-interactive run, or
// reports that the result needs interactive input.
func (s *Session) Confirm(result Result, assumeYes bool) (Result, error) {
	switch {
	case result.RequestPassword:
		return Result{}, fmt.Errorf("password entry is not available in scripted mode")
	case result.RequestNotes:
		return Result{}, fmt.Errorf("note editing is not available in scripted mode")
	case result.ConfirmReload, result.ConfirmDeleteTask != 0, result.ConfirmDeleteProject != nil, result.ConfirmFlash != nil:
		if !assumeYes {
			return Result{}, fmt.Errorf("confirmation required; use --yes to proceed")
		}
	default:
		return result, nil
	}
	switch {
	case result.ConfirmFlash != nil:
		return s.ConfirmFlash(result.ConfirmFlash)
	case result.ConfirmDeleteTask != 0:
		return s.ConfirmDeleteTask(result.ConfirmDeleteTask)
	case result.ConfirmDeleteProject != nil:
		return s.ConfirmDeleteProject(result.ConfirmDeleteProject)
	}
	return s.ConfirmReload()
}
