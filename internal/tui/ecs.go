package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/render"
)

type ecsLoaded struct {
	rows []app.ECSRow
	err  error
}

type ecsModel struct {
	load                  tea.Cmd
	loading               bool
	rows, visible         []app.ECSRow
	filter                string
	cursor, width, height int
	selected              *app.ECSTarget
	err                   error
}

func SelectECS(ctx context.Context, tty *os.File, filter string, search func(context.Context) ([]app.ECSRow, error)) (*app.ECSTarget, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := ecsModel{filter: filter, loading: true, load: func() tea.Msg {
		rows, err := search(ctx)
		return ecsLoaded{rows, err}
	}}
	result, err := tea.NewProgram(m, tea.WithInput(tty), tea.WithOutput(tty), tea.WithContext(ctx)).Run()
	if err != nil {
		return nil, err
	}
	final := result.(ecsModel)
	return final.selected, final.err
}

func (m ecsModel) Init() tea.Cmd { return m.load }

func (m ecsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case ecsLoaded:
		if v.err != nil {
			m.err = v.err
			return m, tea.Quit
		}
		previous := app.ECSTarget{}
		if len(m.visible) > 0 {
			previous = m.visible[m.cursor].ECSTarget
		}
		m.loading = false
		m.rows = v.rows
		m.visible = app.FilterECS(m.rows, m.filter)
		m.cursor = 0
		for i, r := range m.visible {
			if r.ECSTarget == previous {
				m.cursor = i
				break
			}
		}
	case tea.KeyMsg:
		switch v.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			return m, tea.Quit
		case tea.KeyCtrlR:
			if !m.loading {
				m.loading = true
				return m, m.load
			}
		case tea.KeyEnter:
			if !m.loading && len(m.visible) > 0 && m.visible[m.cursor].Exec == app.ECSReady {
				dest := m.visible[m.cursor].ECSTarget
				m.selected = &dest
				return m, tea.Quit
			}
		case tea.KeyUp:
			m.cursor = max(0, m.cursor-1)
		case tea.KeyDown:
			if m.cursor+1 < len(m.visible) {
				m.cursor++
			}
		case tea.KeyRunes, tea.KeySpace, tea.KeyBackspace, tea.KeyCtrlH:
			if v.Type == tea.KeyBackspace || v.Type == tea.KeyCtrlH {
				m.filter = removeLastGrapheme(m.filter)
			} else if v.Type == tea.KeySpace {
				m.filter += " "
			} else {
				m.filter += string(v.Runes)
			}
			m.visible = app.FilterECS(m.rows, m.filter)
			m.cursor = 0
		}
	}
	return m, nil
}

func ECSTable(rows []app.ECSRow, width, cursor int) string {
	header := []string{"REGION", "CLUSTER", "SERVICE", "CONTAINER", "TASK ID", "EXEC"}
	if cursor >= 0 {
		header = append([]string{""}, header...)
	}
	table := render.Table{Gap: 2, Width: width, Rows: [][]string{header}}
	for i, r := range rows {
		service := r.Service
		if service == "" {
			service = "-"
		}
		cells := []string{r.Region, r.Cluster, service, r.Container, r.TaskID(), r.Exec}
		if cursor >= 0 {
			marker := ""
			if i == cursor {
				marker = ">"
			}
			cells = append([]string{marker}, cells...)
		}
		table.Rows = append(table.Rows, cells)
	}
	return table.String()
}

func (m ecsModel) View() string {
	var b strings.Builder
	b.WriteString(render.Line(m.width, 2, "ECS Exec", "Filter: "+m.filter) + "\n")
	switch {
	case m.loading:
		b.WriteString("Searching...\n")
	case len(m.visible) == 0:
		b.WriteString("No matching containers\n")
	default:
		size := max(1, m.height-5)
		start := max(0, m.cursor-size+1)
		b.WriteString(ECSTable(m.visible[start:min(len(m.visible), start+size)], m.width, m.cursor-start))
		row := m.visible[m.cursor]
		b.WriteString(render.Line(m.width, 2, fmt.Sprintf("%d/%d", m.cursor+1, len(m.visible)), row.TaskID(), row.Exec) + "\n")
	}
	b.WriteString(render.Line(m.width, 2, "↑↓ select", "Enter connect", "Ctrl+R refresh", "Esc cancel") + "\n")
	return b.String()
}
