package interpreter

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageProcess = "usage: process [<id>]"
	usageWorries = "usage: worries [all | show <id> | resolve <id> | dismiss <id> | reopen <id> | note <id> <text>]"
)

// processor walks through inbox entries, asking a few short questions about
// each one. Every entry is saved as soon as it is answered, so stopping at any
// point never loses progress.
type processor struct {
	s     *Session
	queue []model.MindEntry
	done  int
}

// process starts the processing workflow for the whole inbox or one entry.
func (s *Session) process(args []string) (Result, error) {
	if len(args) > 1 {
		return Result{}, fmt.Errorf(usageProcess)
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	data, err := s.mind.ReadMind(s.mindUser())
	if err != nil {
		return Result{}, err
	}
	queue := mind.Inbox(data)
	if len(args) == 1 {
		id, err := parseMindID(args[0])
		if err != nil {
			return Result{}, err
		}
		e := mind.Find(&data, id)
		if e == nil {
			return Result{}, fmt.Errorf("entry %d not found", id)
		}
		if e.Status != model.MindInbox {
			return Result{}, fmt.Errorf("entry %d has already been processed", id)
		}
		queue = []model.MindEntry{*e}
	}
	if len(queue) == 0 {
		return messageResult("Inbox is empty.\n", model.RoleMessageInfo), nil
	}
	if s.preview {
		return Result{}, nil
	}
	p := &processor{s: s, queue: queue}
	var out outputBuilder
	out.styled("Enter keeps the current answer, s skips an item, q stops.\n", model.RoleMessageInfo)
	p.next(&out)
	return out.result(), nil
}

func parseMindID(word string) (int, error) {
	id, err := strconv.Atoi(strings.TrimPrefix(word, "#"))
	if err != nil || id < 1 {
		return 0, fmt.Errorf("invalid entry ID %q", word)
	}
	return id, nil
}

func (p *processor) summary() string {
	if p.done == 1 {
		return "Processed 1 item."
	}
	return fmt.Sprintf("Processed %d items.", p.done)
}

func (p *processor) finish(out *outputBuilder, message string) {
	p.s.pending = nil
	out.styled(message+"\n", model.RoleMessageInfo)
}

// next presents the next entry, or ends the workflow when none remain.
func (p *processor) next(out *outputBuilder) {
	if len(p.queue) == 0 {
		p.finish(out, p.summary())
		return
	}
	e := p.queue[0]
	out.WriteByte('\n')
	out.styled(fmt.Sprintf("#%d", e.ID), model.RoleTaskID)
	fmt.Fprintf(out, " [%s] ", e.Type)
	out.styled(e.Title, model.RoleTaskTitle)
	out.WriteByte('\n')
	p.askType(e, out)
}

// ask installs a prompt whose answer is handled by handle. The shared answers
// s (skip) and q (quit) are handled here.
func (p *processor) ask(prompt string, e model.MindEntry, handle func(answer string, out *outputBuilder) error) {
	p.s.pending = &pendingInput{
		prompt: prompt,
		cancel: func() string { return "Processing stopped. " + p.summary() },
		handle: func(line string) (Result, error) {
			var out outputBuilder
			switch strings.ToLower(strings.TrimSpace(line)) {
			case "q", "quit":
				p.finish(&out, "Stopped. "+p.summary())
				return out.result(), nil
			case "s", "skip":
				p.queue = p.queue[1:]
				out.styled("Skipped; it stays in the inbox.\n", model.RoleMessageInfo)
				p.next(&out)
				return out.result(), nil
			}
			if err := handle(strings.TrimSpace(line), &out); err != nil {
				return Result{}, err
			}
			return out.result(), nil
		},
	}
}

func (p *processor) askType(e model.MindEntry, out *outputBuilder) {
	for i, t := range mind.Types {
		fmt.Fprintf(out, "  %d. %s%s\n", i+1, strings.ToUpper(string(t[:1])), t[1:])
	}
	p.ask("Category ["+string(e.Type)+"]> ", e, func(answer string, out *outputBuilder) error {
		typ := e.Type
		if answer != "" {
			var err error
			if typ, err = mind.ParseType(answer); err != nil {
				return err
			}
		}
		c := mind.Classification{Type: typ}
		if typ == model.MindWorry {
			p.askControl(e, c, out)
		} else {
			p.askActionable(e, c)
		}
		return nil
	})
}

func (p *processor) askControl(e model.MindEntry, c mind.Classification, out *outputBuilder) {
	out.WriteString("  1. I can act on it\n  2. I can influence it, but not control it\n  3. It is outside my control\n")
	p.ask("Control [3]> ", e, func(answer string, out *outputBuilder) error {
		if answer == "" {
			answer = "3"
		}
		control, err := mind.ParseControl(answer)
		if err != nil {
			return err
		}
		c.Control = control
		if control == model.ControlNone {
			c.Actionable = model.ActionableNo
			return p.save(e, c, out)
		}
		p.askActionable(e, c)
		return nil
	})
}

func (p *processor) askActionable(e model.MindEntry, c mind.Classification) {
	defaultYes := c.Type == model.MindTask
	p.ask(ynPrompt("Actionable? ", defaultYes), e, func(answer string, out *outputBuilder) error {
		yes, err := parseYesNo(answer, defaultYes)
		if err != nil {
			return err
		}
		if !yes {
			c.Actionable = model.ActionableNo
			if c.Type == model.MindIdea || c.Type == model.MindWorry {
				return p.save(e, c, out)
			}
			return p.askKeep(e, c, out)
		}
		c.Actionable = model.ActionableYes
		if c.Control == "" {
			c.Control = model.ControlAct
		}
		p.askConvert(e, c)
		return nil
	})
}

// askKeep decides the fate of a non-actionable thought: let it go, or keep it.
func (p *processor) askKeep(e model.MindEntry, c mind.Classification, out *outputBuilder) error {
	p.ask(ynPrompt("Keep it? ", false), e, func(answer string, out *outputBuilder) error {
		keep, err := parseYesNo(answer, false)
		if err != nil {
			return err
		}
		c.Keep = keep
		return p.save(e, c, out)
	})
	return nil
}

func (p *processor) askConvert(e model.MindEntry, c mind.Classification) {
	defaultYes := c.Type != model.MindWorry
	p.ask(ynPrompt("Convert to task? ", defaultYes), e, func(answer string, out *outputBuilder) error {
		yes, err := parseYesNo(answer, defaultYes)
		if err != nil {
			return err
		}
		if !yes {
			return p.save(e, c, out)
		}
		if !p.s.canWorkOnTasks() {
			return fmt.Errorf("%w: read-only users cannot create tasks", errPermission)
		}
		p.askProject(e, c, out)
		return nil
	})
}

func (p *processor) writableProjects() []string {
	cfg := p.s.runtime.Running()
	var names []string
	for _, project := range cfg.Projects {
		if p.s.projectAccess(cfg, project.Name) == auth.AccessWrite {
			names = append(names, project.Name)
		}
	}
	return names
}

func (p *processor) askProject(e model.MindEntry, c mind.Classification, out *outputBuilder) {
	projects := p.writableProjects()
	if len(projects) == 0 {
		p.askTags(e, c, "")
		return
	}
	out.styled("Project:\n", model.RoleShowFieldName)
	for i, name := range projects {
		fmt.Fprintf(out, "  %d. %s\n", i+1, name)
	}
	p.ask("Project [none]> ", e, func(answer string, out *outputBuilder) error {
		project := ""
		if answer != "" {
			n, err := strconv.Atoi(answer)
			for i, name := range projects {
				if err == nil && n == i+1 || strings.EqualFold(name, answer) {
					project = name
				}
			}
			if project == "" {
				return fmt.Errorf("project %q not found", answer)
			}
		}
		p.askTags(e, c, project)
		return nil
	})
}

func (p *processor) askTags(e model.MindEntry, c mind.Classification, project string) {
	p.ask("Tags (comma-separated, Enter for none)> ", e, func(answer string, out *outputBuilder) error {
		cfg := p.s.runtime.Running()
		var tags []string
		for _, word := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
			found := ""
			for _, tag := range cfg.Tags {
				if strings.EqualFold(tag.Name, word) {
					found = tag.Name
				}
			}
			if found == "" {
				return fmt.Errorf("tag %q not found", word)
			}
			tags = append(tags, found)
		}
		return p.convert(e, c, project, tags, out)
	})
}

// convert creates a regular task through the task engine, then links the entry.
func (p *processor) convert(e model.MindEntry, c mind.Classification, project string, tags []string, out *outputBuilder) error {
	s := p.s
	id := 0
	nextSavedID := s.runtime.Startup().NextTaskID
	err := s.runtime.Update(func(cfg *model.Config) error {
		if hasDefaultProject(*cfg) {
			return fmt.Errorf("rename the existing project %q before creating tasks", "default")
		}
		var err error
		id, err = s.appendTask(cfg, e.Title, project, nextSavedID, tags)
		return err
	})
	if err != nil {
		return err
	}
	c.TaskID = id
	c.Tags = tags
	if err := p.save(e, c, out); err != nil {
		s.pending = nil
		return fmt.Errorf("task %d was created but the mind entry could not be updated: %w", id, err)
	}
	return nil
}

// save stores the classification, reports the outcome and moves on.
func (p *processor) save(e model.MindEntry, c mind.Classification, out *outputBuilder) error {
	err := p.s.mind.UpdateMind(p.s.mindUser(), func(d *model.MindData) error {
		return mind.Classify(d, e.ID, c, time.Now())
	})
	if err != nil {
		return err
	}
	p.done++
	p.queue = p.queue[1:]
	if c.TaskID != 0 {
		out.styled(fmt.Sprintf("Task #%d created.\n", c.TaskID), model.RoleMessageSuccess)
		out.styled(fmt.Sprintf("Mind entry #%d linked to task #%d.\n", e.ID, c.TaskID), model.RoleMessageSuccess)
	} else {
		out.styled("Saved.\n", model.RoleMessageInfo)
	}
	p.next(out)
	return nil
}

func ynPrompt(question string, defaultYes bool) string {
	if defaultYes {
		return question + "[Y/n]> "
	}
	return question + "[y/N]> "
}

func parseYesNo(answer string, defaultYes bool) (bool, error) {
	switch strings.ToLower(answer) {
	case "":
		return defaultYes, nil
	case "y", "yes":
		return true, nil
	case "n", "no":
		return false, nil
	}
	return false, fmt.Errorf("answer y or n")
}

// MindWorryData is the machine-readable form of a worry.
type MindWorryData struct {
	ID         int      `json:"id"`
	Status     string   `json:"status"`
	Title      string   `json:"title"`
	Captured   string   `json:"captured"`
	Control    string   `json:"control,omitempty"`
	Actionable string   `json:"actionable,omitempty"`
	Notes      []string `json:"notes,omitempty"`
}

var controlLabels = map[model.MindControl]string{
	model.ControlAct:       "can act",
	model.ControlInfluence: "can influence",
	model.ControlNone:      "outside control",
}

func worryData(e model.MindEntry) MindWorryData {
	return MindWorryData{ID: e.ID, Status: string(e.Status), Title: e.Title, Captured: e.CreatedAt.Local().Format(time.DateOnly),
		Control: string(e.Control), Actionable: string(e.Actionable), Notes: e.Notes}
}

// worriesCommand lists and manages worries. They never become tasks here.
func (s *Session) worriesCommand(args []string) (Result, error) {
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	if len(args) == 0 {
		return s.showWorries(false)
	}
	sub, err := resolve(args[0], []string{"all", "show", "resolve", "dismiss", "reopen", "note"})
	if err != nil {
		return Result{}, fmt.Errorf(usageWorries)
	}
	if sub == "all" {
		if len(args) != 1 {
			return Result{}, fmt.Errorf(usageWorries)
		}
		return s.showWorries(true)
	}
	if len(args) < 2 || sub != "note" && len(args) != 2 || sub == "note" && len(args) < 3 {
		return Result{}, fmt.Errorf(usageWorries)
	}
	id, err := parseMindID(args[1])
	if err != nil {
		return Result{}, err
	}
	if sub == "show" {
		return s.showWorry(id)
	}
	if s.preview {
		return Result{}, nil
	}
	now := time.Now()
	err = s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error {
		switch sub {
		case "resolve":
			return mind.SetWorryStatus(d, id, model.MindResolved, now)
		case "dismiss":
			return mind.SetWorryStatus(d, id, model.MindDismissed, now)
		case "reopen":
			return mind.SetWorryStatus(d, id, model.MindOpen, now)
		}
		if e := mind.Find(d, id); e == nil || e.Type != model.MindWorry {
			return fmt.Errorf("worry %d not found", id)
		}
		return mind.AddNote(d, id, strings.Join(args[2:], " "), now)
	})
	if err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Worry #%d updated.\n", id), model.RoleMessageSuccess), nil
}

func (s *Session) showWorries(all bool) (Result, error) {
	data, err := s.mind.ReadMind(s.mindUser())
	if err != nil {
		return Result{}, err
	}
	worries := mind.Worries(data, all)
	items := make([]MindWorryData, 0, len(worries))
	rows := make([][]string, 0, len(worries))
	for _, e := range worries {
		item := worryData(e)
		items = append(items, item)
		control := controlLabels[e.Control]
		if control == "" {
			control = "not processed"
		}
		rows = append(rows, []string{fmt.Sprint(e.ID), string(e.Status), control, item.Captured, e.Title})
	}
	if len(rows) == 0 {
		result := messageResult("No open worries.\n", model.RoleMessageInfo)
		result.Data = items
		return result, nil
	}
	result := formatTable([]tableColumn{{"ID", 2}, {"STATUS", 6}, {"CONTROL", 7}, {"CAPTURED", 10}, {"WORRY", 5}}, rows, func(column int, _ []string) string {
		switch column {
		case 0:
			return model.RoleTaskID
		case 4:
			return model.RoleTaskTitle
		}
		return ""
	}, "worries")
	result.Data = items
	return result, nil
}

func (s *Session) showWorry(id int) (Result, error) {
	data, err := s.mind.ReadMind(s.mindUser())
	if err != nil {
		return Result{}, err
	}
	e := mind.Find(&data, id)
	if e == nil || e.Type != model.MindWorry {
		return Result{}, fmt.Errorf("worry %d not found", id)
	}
	var out outputBuilder
	out.field("Worry", fmt.Sprintf("#%d %s", e.ID, e.Title), model.RoleTaskTitle)
	out.field("Status", string(e.Status), "")
	out.field("Captured", e.CreatedAt.Local().Format(time.DateOnly), "")
	if label := controlLabels[e.Control]; label != "" {
		out.field("Control", label, "")
	}
	if e.Actionable != "" {
		out.field("Actionable", string(e.Actionable), "")
	}
	if e.TaskID != 0 {
		out.field("Task", fmt.Sprintf("#%d", e.TaskID), model.RoleTaskID)
	}
	for i, note := range e.Notes {
		out.field(fmt.Sprintf("Note %d", i+1), note, "")
	}
	result := out.result()
	result.Data = worryData(*e)
	return result, nil
}
