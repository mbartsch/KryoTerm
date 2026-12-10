package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var connectProtocols = []string{"SSH", "Telnet", "Serial", "SFTP"}

// connectForm is the Connect dialog's state, which outlives the dialog as
// the web form did: it resets after a connection.
type connectForm struct {
	open        *ui.Signal[bool]
	protocol    *ui.Signal[string]
	destination *ui.Signal[string]
	port        *ui.Signal[string]
	problem     *ui.Signal[string]
	busy        *ui.Signal[bool]
	devices     *ui.Signal[[]string]
}

func newConnectForm() *connectForm {
	return &connectForm{
		open: ui.NewSignal(false), protocol: ui.NewSignal("SSH"), destination: ui.NewSignal(""),
		port: ui.NewSignal(""), problem: ui.NewSignal(""), busy: ui.NewSignal(false),
		devices: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
	}
}

func (f *connectForm) reset() {
	f.protocol.Set("SSH")
	f.destination.Set("")
	f.port.Set("")
	f.problem.Set("")
}

func (a *nativeApp) openConnect() {
	a.connect.problem.Set("")
	a.connect.open.Set(true)
}

// openConnectAs opens the connect dialog set to protocol.
func (a *nativeApp) openConnectAs(protocol string) {
	a.connect.protocol.Set(protocol)
	a.openConnect()
}

// connectRequest turns the form into session options, as the web form
// did, or into a file transfer target for SFTP.
func connectRequest(protocol, destination, port string) (options sessionOptions, files *fileTarget, err error) {
	destination = strings.TrimSpace(destination)
	if destination == "" {
		return options, nil, fmt.Errorf("Enter an SSH host or config alias")
	}
	port = strings.TrimSpace(port)
	if protocol == "Serial" {
		baud := 0
		if port != "" {
			if baud, err = strconv.Atoi(port); err != nil || baud < 0 || baud > 4_000_000 {
				return options, nil, fmt.Errorf("Enter a baud rate up to 4000000")
			}
		}
		return sessionOptions{Protocol: "serial", Address: destination, Baud: baud}, nil, nil
	}
	var number uint64
	if port != "" {
		// Parsed at 16 bits, so the conversions below cannot overflow.
		if number, err = strconv.ParseUint(port, 10, 16); err != nil {
			return options, nil, fmt.Errorf("Enter a port from 1 to 65535")
		}
	}
	switch protocol {
	case "SFTP":
		return options, &fileTarget{Destination: destination, Port: uint16(number)}, nil
	default:
		return sessionOptions{Protocol: strings.ToLower(protocol), Address: destination, Port: uint16(number)}, nil, nil
	}
}

func (a *nativeApp) submitConnect() {
	f := a.connect
	if f.busy.Peek() {
		return
	}
	f.problem.Set("")
	options, target, err := connectRequest(f.protocol.Peek(), f.destination.Peek(), f.port.Peek())
	if err != nil {
		f.problem.Set(err.Error())
		return
	}
	if target != nil {
		title := strings.TrimSpace(f.destination.Peek())
		f.open.Set(false)
		f.reset()
		a.openFiles(*target, title)
		return
	}
	f.busy.Set(true)
	a.start(options, func(info sessionInfo, err error) {
		f.busy.Set(false)
		if err != nil {
			f.problem.Set(err.Error())
			return
		}
		a.placeNew(info.ID)
		f.open.Set(false)
		f.reset()
	})
}

func (a *nativeApp) connectDialog() {
	f := a.connect
	c := ui.Current()
	ui.Watch(f.protocol.Get, func(protocol, previous string) {
		if protocol == previous {
			return
		}
		f.port.Set("")
		if protocol == "Serial" {
			go func() {
				devices := serialDevices()
				c.Post(func() { f.devices.Set(devices) })
			}()
		}
	})
	serial := func() bool { return f.protocol.Get() == "Serial" }
	ui.Dialog(f.open, func(panel ui.Element) {
		panel.Label("Connect").Style(s.Width(440), s.Gap(8))
		ui.Text("Connect").Style(titleStyle)
		ui.Column().Style(fieldStyle).Children(func() {
			ui.Text("Protocol")
			ui.Select(f.protocol, connectProtocols).Label("Protocol")
		})
		ui.Column().Style(fieldStyle).Children(func() {
			ui.Text(func() string {
				if serial() {
					return "Serial device"
				}
				return "Host or SSH config alias"
			})
			placeholder := func() string {
				switch f.protocol.Get() {
				case "Serial":
					return "COM3 or /dev/ttyUSB0"
				case "Telnet":
					return "example.com"
				}
				return "user@example.com"
			}
			ui.Show(serial, func() {
				ui.Autocomplete(f.destination, f.devices).Placeholder(placeholder).MaxLength(320).
					OnSubmit(a.submitConnect).Label("Serial device").Focus()
			}, func() {
				ui.TextInput(f.destination).Placeholder(placeholder).MaxLength(320).
					OnSubmit(a.submitConnect).Label("Host or SSH config alias").Focus()
			})
		})
		ui.Column().Style(fieldStyle).Children(func() {
			ui.Text(func() string {
				if serial() {
					return "Baud rate"
				}
				return "Port"
			})
			ui.TextInput(f.port).OnSubmit(a.submitConnect).Placeholder(func() string {
				switch f.protocol.Get() {
				case "Serial":
					return "9600"
				case "Telnet":
					return "23"
				}
				return "22"
			}).Label("Port")
		})
		ui.Show(func() bool { p := f.protocol.Get(); return p == "SSH" || p == "SFTP" }, func() {
			ui.Text("Uses your OpenSSH keys, agent and known hosts.").Style(mutedText)
		})
		ui.Show(func() bool { return f.problem.Get() != "" }, func() {
			ui.Text(f.problem).Style(errorText).Role(ui.RoleAlert)
		})
		ui.Row().Style(buttonRow).Children(func() {
			ui.Button("Cancel").OnClick(func() { f.open.Set(false) })
			ui.PrimaryButton(func() string {
				if f.busy.Get() {
					return "Connecting…"
				}
				return "Connect"
			}).Label("Connect").Disabled(f.busy).OnClick(a.submitConnect)
		})
	})
}
