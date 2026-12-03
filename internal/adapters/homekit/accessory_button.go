package homekit

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/brutella/hap/characteristic"
	"github.com/brutella/hap/service"
)

const (
	// serviceLabelSlot is reserved for the ServiceLabel of a multi-button
	// accessory; the store never allocates it to an assignment.
	serviceLabelSlot = 1<<16 - 1
	// heldRepeatWindow ends a hold that sends no further held event.
	heldRepeatWindow = 2 * time.Second
	eventHeld        = "held"
)

type buttonBinding struct {
	entity string
	press  func(int)
}

// pressEvents maps the Entity Event names of Zigbee2MQTT actions and Z-Wave
// Central Scenes to HomeKit presses. Other names are ignored.
func pressEvents() map[string]int {
	return map[string]int{
		"single":     characteristic.ProgrammableSwitchEventSinglePress,
		"pressed":    characteristic.ProgrammableSwitchEventSinglePress,
		"double":     characteristic.ProgrammableSwitchEventDoublePress,
		"pressed_2x": characteristic.ProgrammableSwitchEventDoublePress,
		"hold":       characteristic.ProgrammableSwitchEventLongPress,
		eventHeld:    characteristic.ProgrammableSwitchEventLongPress,
	}
}

// mapButtons adds a StatelessProgrammableSwitch for each button role. Several
// buttons are numbered in persisted slot order under one ServiceLabel.
func mapButtons(b *accessoryBuilder) error {
	var buttons []RoleAssignment
	for _, item := range b.exposure.Entities {
		if item.Role == roleButton {
			buttons = append(buttons, item)
		}
	}
	if len(buttons) == 0 {
		return nil
	}
	slices.SortFunc(buttons, func(x, y RoleAssignment) int {
		return cmp.Compare(b.exposure.Slots[slot(x)], b.exposure.Slots[slot(y)])
	})
	primary := !slices.ContainsFunc(b.accessory.Ss, func(s *service.S) bool { return s.Primary })
	labeled := len(buttons) > 1
	for index, item := range buttons {
		s := service.NewStatelessProgrammableSwitch()
		s.ProgrammableSwitchEvent.ValidVals = supportedPresses(b.inventory.Entities[item.EntityID])
		if labeled {
			label := characteristic.NewServiceLabelIndex()
			if err := label.SetValue(index + 1); err != nil {
				return err
			}
			s.AddC(label.C)
		}
		event := s.ProgrammableSwitchEvent
		b.buttons = append(b.buttons, buttonBinding{entity: item.EntityID, press: func(press int) {
			// Only presses the button lists are valid; Core accepts only listed events.
			_ = event.SetValue(press)
		}})
		if err := b.addService(slot(item), s.S, primary && index == 0); err != nil {
			return err
		}
	}
	if labeled {
		label := service.NewServiceLabel()
		err := label.ServiceLabelNamespace.SetValue(characteristic.ServiceLabelNamespaceArabicNumerals)
		if err != nil {
			return err
		}
		if err = assignServiceIDs(label.S, serviceLabelSlot); err != nil {
			return err
		}
		b.accessory.AddS(label.S)
	}
	return nil
}

// supportedPresses lists the presses an event source can send, so Apple Home
// offers only those.
func supportedPresses(entity Entity) []int {
	names := supportValue[struct {
		Events struct {
			Names []string `json:"names"`
		} `json:"events"`
	}](entity).Events.Names
	var presses []int
	for _, name := range names {
		if press, ok := pressEvents()[name]; ok && !slices.Contains(presses, press) {
			presses = append(presses, press)
		}
	}
	slices.Sort(presses)
	return presses
}

func pressEventNames() []string { return slices.Sorted(maps.Keys(pressEvents())) }

// pressFilter turns Entity Events into HomeKit presses. A held Z-Wave paddle
// repeats held until it is released; only the first held of a hold becomes a
// long press. A hold ends at released, any other event, or a gap of
// heldRepeatWindow without held.
type pressFilter struct {
	held map[string]time.Time
}

func (f *pressFilter) press(event EntityEventFact) (int, bool) {
	last, holding := f.held[event.EntityID]
	if event.Name != eventHeld {
		delete(f.held, event.EntityID)
		press, ok := pressEvents()[event.Name]
		return press, ok
	}
	if f.held == nil {
		f.held = make(map[string]time.Time)
	}
	f.held[event.EntityID] = event.ReportedAt
	if holding && event.ReportedAt.Sub(last) < heldRepeatWindow {
		return 0, false
	}
	return characteristic.ProgrammableSwitchEventLongPress, true
}
