package parser

import (
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/vmware/govmomi/vim25/types"
)

type Event struct {
	EventType string          `json:"event_type"`
	ChainID   int32           `json:"chain_id"`
	IsTask    bool            `json:"is_task"`
	Source    string          `json:"source"`
	Message   string          `json:"message"`
	Timestamp string          `json:"timestamp"`
	FullData  types.BaseEvent `json:"full_data"`

	Username       string          `json:"username,omitempty"`
	VMEmsRef       string          `json:"vm_ems_ref,omitempty"`
	VMName         string          `json:"vm_name,omitempty"`
	DestVMName     string          `json:"dest_vm_name,omitempty"`
	HostName       string          `json:"host_name,omitempty"`
	HostEmsRef     string          `json:"host_ems_ref,omitempty"`
	DestHostEmsRef string          `json:"dest_host_ems_ref,omitempty"`
	DestHostName   string          `json:"dest_host_name,omitempty"`
	EmsID          json.RawMessage `json:"ems_id,omitempty"`
}

func Parse(base types.BaseEvent) *Event {
	e := base.GetEvent()
	_, isTask := base.(*types.TaskEvent)

	timestamp := ""
	if !e.CreatedTime.IsZero() {
		timestamp = e.CreatedTime.UTC().Format("2006-01-02 15:04:05 UTC")
	}

	out := &Event{
		EventType: EventType(base),
		ChainID:   e.ChainId,
		IsTask:    isTask,
		Source:    "VC",
		Message:   e.FullFormattedMessage,
		Timestamp: timestamp,
		FullData:  base,
	}

	if strings.TrimSpace(e.UserName) != "" {
		out.Username = e.UserName
	}

	out.parseVM(base, e)
	if e.Host != nil {
		out.HostName = e.Host.Name
		out.HostEmsRef = e.Host.Host.Value
	}

	return out
}

// EventType is the vim type name, except TaskEvent and EventEx which carry their own type.
func EventType(base types.BaseEvent) string {
	switch e := base.(type) {
	case *types.TaskEvent:
		return resolveTaskEventType(e)
	case *types.EventEx:
		if strings.TrimSpace(e.EventTypeId) != "" {
			return e.EventTypeId
		}
	}
	return reflect.TypeOf(base).Elem().Name()
}

func resolveTaskEventType(event *types.TaskEvent) string {
	name := event.Info.Name
	descID := event.Info.DescriptionId

	switch {
	case name == "":
		if strings.EqualFold(event.FullFormattedMessage, "task: power on virtual machine") {
			return "PowerOnVM_Task"
		}
		if descID == "Drm.ExecuteVMotionLRO" {
			return "DrsMigrateVM_Task"
		}
		return "TaskEvent"
	case name == "Rename_Task" || name == "Destroy_Task":
		entity, _, _ := strings.Cut(descID, ".")
		switch entity {
		case "VirtualMachine":
			entity = "VM"
		case "ClusterComputeResource":
			entity = "Cluster"
		}
		return strings.ReplaceAll(name, "_", entity+"_")
	default:
		return name
	}
}

func (e *Event) parseVM(base types.BaseEvent, evt *types.Event) {
	if evt.Vm != nil {
		e.VMEmsRef = evt.Vm.Vm.Value
		e.VMName = cgiUnescape(evt.Vm.Name)
	}

	switch ev := base.(type) {
	case *types.VmDeployedEvent:
		if ev.SrcTemplate.Vm.Value != "" {
			e.VMEmsRef = ev.SrcTemplate.Vm.Value
			e.VMName = cgiUnescape(ev.SrcTemplate.Name)
		}
	case *types.VmBeingClonedEvent:
		e.DestVMName = ev.DestName
		if ev.DestHost.Host.Value != "" {
			e.DestHostEmsRef = ev.DestHost.Host.Value
			e.DestHostName = ev.DestHost.Name
		}
	case *types.VmBeingHotMigratedEvent:
		if ev.DestHost.Host.Value != "" {
			e.DestHostEmsRef = ev.DestHost.Host.Value
			e.DestHostName = ev.DestHost.Name
		}
	}
}

// cgiUnescape mimics Ruby's CGI.unescape: invalid escapes pass through literally.
func cgiUnescape(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	if !strings.Contains(s, "%") {
		return s
	}

	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, okHi := fromHex(s[i+1])
			lo, okLo := fromHex(s[i+2])
			if okHi && okLo {
				out = append(out, hi<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}

	if !utf8.Valid(out) {
		return s
	}
	return string(out)
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
