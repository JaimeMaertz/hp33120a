//go:build windows

// Package hp33120a drives an HP 33120A function/arbitrary waveform
// generator over GPIB, using github.com/JaimeMaertz/gpib to talk to the
// instrument. Command mnemonics and response formats follow the HP 33120A
// Function Generator/Arbitrary Waveform Generator User's Guide (HP part
// no. 33120-90005), Chapter 4 — Remote Interface Reference.
//
// A Device is not safe for concurrent use — see gpib.Device.
package hp33120a

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/JaimeMaertz/gpib"
)

// Device controls one HP 33120A function generator over GPIB. The zero
// value is not usable; call New to obtain a ready Device.
type Device struct {
	name string
	gpib gpib.Device
}

// New opens the named GPIB device at address, confirms it responds to
// *IDN?, and returns a Device ready for use.
func New(name string, address uint16) (*Device, error) {
	fg := &Device{name: name}

	if err := fg.gpib.Open(name, address); err != nil {
		return nil, fmt.Errorf("hp33120a: opening %q: %w", name, err)
	}

	if _, err := fg.GetID(); err != nil {
		fg.gpib.Close()
		return nil, fmt.Errorf("hp33120a: querying ID: %w", err)
	}

	return fg, nil
}

// GetID sends *IDN? and returns the function generator's identification
// string.
func (fg *Device) GetID() (string, error) {
	return fg.WriteRead("*IDN?")
}

// Waveform selects an output or modulating waveform shape (page 145).
type Waveform int

const (
	Sinusoid Waveform = iota
	Square
	Triangle
	Ramp
	Noise
	User
	DC
)

var waveformNames = [...]string{
	"SIN",
	"SQU",
	"TRI",
	"RAMP",
	"NOIS",
	"USER",
	"DC",
}

// DefaultArbitraryWaveform selects one of the five arbitrary waveforms
// built into non-volatile memory (page 176).
type DefaultArbitraryWaveform int

const (
	SINC DefaultArbitraryWaveform = iota
	NEG_RAMP
	EXP_RISE
	EXP_FALL
	CARDIAC
)

var defaultArbitraryWaveformNames = [...]string{
	"SINC",
	"NEG_RAMP",
	"EXP_RISE",
	"EXP_FALL",
	"CARDIAC",
}

// VoltageUnit selects the unit used for output amplitude (page 150).
type VoltageUnit int

const (
	Vpp VoltageUnit = iota
	Vrms
	Dbm
)

var voltageUnitNames = [...]string{"VPP", "VRMS", "DBM"}

// Source selects an internal or external signal source, used by FSK and
// burst modulation (pages 164, 168).
type Source int

const (
	SourceInternal Source = iota
	SourceExternal
)

var sourceNames = [...]string{"INT", "EXT"}

// AMSource selects the amplitude-modulation source (page 156). AM's
// "internal" option always adds the external signal too — see AMSourceBoth.
type AMSource int

const (
	AMSourceBoth AMSource = iota
	AMSourceExternal
)

var amSourceNames = [...]string{"BOTH", "EXT"}

// TriggerSource selects where sweep and burst triggers come from
// (page 165).
type TriggerSource int

const (
	TriggerImmediate TriggerSource = iota
	TriggerExternal
	TriggerBus
)

var triggerSourceNames = [...]string{"IMM", "EXT", "BUS"}

// lookupIndex returns the index of response in names, or an error if
// response doesn't match any of them.
func lookupIndex(names []string, response string) (int, error) {
	for i, name := range names {
		if response == name {
			return i, nil
		}
	}
	return -1, fmt.Errorf("hp33120a: unknown value %q", response)
}

// --- Output Configuration (pages 145-153) ---

// SetWaveform sends FUNCtion:SHAPe to select the output function. The
// selected waveform is output using the previously selected frequency,
// amplitude, and offset. Select User to output the arbitrary waveform
// currently selected by SetUserArbitraryWaveformTo* (page 145).
func (fg *Device) SetWaveform(w Waveform) error {
	return fg.Write(fmt.Sprintf("FUNC:SHAP %s", waveformNames[w]))
}

// GetWaveform sends FUNCtion:SHAPe? and returns the active output function
// (page 145).
func (fg *Device) GetWaveform() (Waveform, error) {
	response, err := fg.WriteRead("FUNC:SHAP?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(waveformNames[:], response)
	if err != nil {
		return 0, err
	}
	return Waveform(i), nil
}

// SetFrequency sends FREQuency to set the output frequency, in Hz. Clamped
// to 100 µHz-15 MHz — the widest range valid for any function; triangle,
// ramp, and arbitrary waveforms have lower per-function ceilings the
// instrument will further clamp to (page 146; the range table is on
// page 58).
func (fg *Device) SetFrequency(f float64) error {
	if f < 100e-6 {
		f = 100e-6
	}
	if f > 15_000_000 {
		f = 15_000_000
	}
	return fg.Write(fmt.Sprintf("FREQ %f", f))
}

// GetFrequency sends FREQuency? and returns the output frequency, in Hz
// (page 146).
func (fg *Device) GetFrequency() (float64, error) {
	return fg.queryFloat("FREQ?")
}

// SetDutyCycle sends PULSe:DCYCle to set the square-wave duty cycle, in
// percent. Only applies to the square waveform. Clamped to 20-80%, the
// widest legal range — above 5 MHz the instrument further narrows this to
// 40-60% (page 147).
func (fg *Device) SetDutyCycle(percent float64) error {
	if percent < 20 {
		percent = 20
	}
	if percent > 80 {
		percent = 80
	}
	return fg.Write(fmt.Sprintf("PULS:DCYC %f", percent))
}

// GetDutyCycle sends PULSe:DCYCle? and returns the duty cycle, in percent
// (page 147).
func (fg *Device) GetDutyCycle() (float64, error) {
	return fg.queryFloat("PULS:DCYC?")
}

// SetVoltage sends VOLTage to set the output amplitude for the currently
// active function, in the units selected by SetVoltageUnit (Vpp, Vrms or
// dBm). It is not clamped here: the legal range depends on the unit (dBm
// values are negative below 0.632 Vpp), the termination (into 50 Ω,
// 50 mVpp-10 Vpp for sine; open circuit 100 mVpp-20 Vpp, page 59) and the
// offset. An out-of-range value is adjusted by the instrument, which logs
// the error to its queue; read it with GetError (page 148).
func (fg *Device) SetVoltage(f float64) error {
	return fg.Write(fmt.Sprintf("VOLT %f", f))
}

// GetVoltage sends VOLTage? and returns the output amplitude, in the units
// selected by SetVoltageUnit (page 149).
func (fg *Device) GetVoltage() (float64, error) {
	return fg.queryFloat("VOLT?")
}

// SetVoltageUnit sends VOLTage:UNIT to select the unit used for output
// amplitude. Does not affect the dc offset unit (page 150).
func (fg *Device) SetVoltageUnit(u VoltageUnit) error {
	return fg.Write(fmt.Sprintf("VOLT:UNIT %s", voltageUnitNames[u]))
}

// GetVoltageUnit sends VOLTage:UNIT? and returns the selected amplitude
// unit (page 150).
func (fg *Device) GetVoltageUnit() (VoltageUnit, error) {
	response, err := fg.WriteRead("VOLT:UNIT?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(voltageUnitNames[:], response)
	if err != nil {
		return 0, err
	}
	return VoltageUnit(i), nil
}

// SetDCVoltageOffset sends VOLTage:OFFSet to set the dc offset voltage for
// the currently active function, in volts. Clamped to ±10 Vdc, the widest
// legal range (open circuit); into 50 Ω the limit is ±5 Vdc (page 149).
// The offset must also satisfy |Voffset| + Vpp/2 ≤ Vmax and
// |Voffset| ≤ 2 × Vpp: at 1 Vpp the offset can't exceed 2 V. The
// instrument adjusts a value that breaks either rule and logs -221 to its
// error queue, so set the amplitude first.
func (fg *Device) SetDCVoltageOffset(f float64) error {
	if f < -10 {
		f = -10
	}
	if f > 10 {
		f = 10
	}
	return fg.Write(fmt.Sprintf("VOLT:OFFS %f", f))
}

// GetDCVoltageOffset sends VOLTage:OFFSet? and returns the dc offset
// voltage, in volts (page 149).
func (fg *Device) GetDCVoltageOffset() (float64, error) {
	return fg.queryFloat("VOLT:OFFS?")
}

// SetOutputTermination50 sends OUTPut:LOAD 50 to tell the instrument the
// output is terminated into 50Ω, so displayed amplitude/offset values match
// what's actually delivered to the load (page 151).
func (fg *Device) SetOutputTermination50() error {
	return fg.Write("OUTP:LOAD 50")
}

// SetOutputTerminationHighZ sends OUTPut:LOAD INFinity to tell the
// instrument the output is terminated into a high-impedance (open-circuit)
// load (page 151).
func (fg *Device) SetOutputTerminationHighZ() error {
	return fg.Write("OUTP:LOAD INF")
}

// GetOutputTermination sends OUTPut:LOAD? and returns the configured
// output impedance in ohms — 50, or 9.9E+37 for high impedance (page 151).
func (fg *Device) GetOutputTermination() (float64, error) {
	return fg.queryFloat("OUTP:LOAD?")
}

// SetSyncOutput sends OUTPut:SYNC to enable or disable the SYNC terminal.
// When disabled, the SYNC terminal's level is indeterminate (page 151).
func (fg *Device) SetSyncOutput(enabled bool) error {
	return fg.Write(fmt.Sprintf("OUTP:SYNC %s", onOff(enabled)))
}

// GetSyncOutput sends OUTPut:SYNC? and returns whether the SYNC terminal is
// enabled (page 151).
func (fg *Device) GetSyncOutput() (bool, error) {
	return fg.queryBool("OUTP:SYNC?")
}

// SaveState sends *SAV to store the current instrument configuration
// (function, frequency, amplitude, offset, duty cycle, and modulation
// parameters) to one of four memory locations. slot must be 0-3; slot 0 is
// overwritten automatically at power-down (page 152).
func (fg *Device) SaveState(slot int) error {
	if slot < 0 || slot > 3 {
		return fmt.Errorf("hp33120a: state slot must be 0-3, got %d", slot)
	}
	return fg.Write(fmt.Sprintf("*SAV %d", slot))
}

// RecallState sends *RCL to recall a previously saved instrument
// configuration. slot must be 0-3 and must have been previously stored with
// SaveState (page 153).
func (fg *Device) RecallState(slot int) error {
	if slot < 0 || slot > 3 {
		return fmt.Errorf("hp33120a: state slot must be 0-3, got %d", slot)
	}
	return fg.Write(fmt.Sprintf("*RCL %d", slot))
}

// DeleteState sends MEMory:STATe:DELete to clear a previously saved
// instrument configuration. slot must be 0-3 (page 153).
func (fg *Device) DeleteState(slot int) error {
	if slot < 0 || slot > 3 {
		return fmt.Errorf("hp33120a: state slot must be 0-3, got %d", slot)
	}
	return fg.Write(fmt.Sprintf("MEM:STAT:DEL %d", slot))
}

// --- Frequency Sweep (pages 171-173) ---

// SetSweepState sends SWEep:STATe to enable or disable frequency sweep.
// Enabling it disables any other active modulation mode (page 172).
func (fg *Device) SetSweepState(state bool) error {
	return fg.Write(fmt.Sprintf("SWE:STAT %s", onOff(state)))
}

// GetSweepState sends SWEep:STATe? and returns whether sweep is enabled
// (page 172).
func (fg *Device) GetSweepState() (bool, error) {
	return fg.queryBool("SWE:STAT?")
}

// SetSweepStartFrequency sends FREQuency:STARt, in Hz. Clamped to
// 10 mHz-15 MHz, the manual's start/stop range (page 171).
func (fg *Device) SetSweepStartFrequency(f float64) error {
	if f < 10e-3 {
		f = 10e-3
	}
	if f > 15_000_000 {
		f = 15_000_000
	}
	return fg.Write(fmt.Sprintf("FREQ:STAR %f", f))
}

// GetSweepStartFrequency sends FREQuency:STARt? and returns the sweep
// start frequency, in Hz (page 171).
func (fg *Device) GetSweepStartFrequency() (float64, error) {
	return fg.queryFloat("FREQ:STAR?")
}

// SetSweepStopFrequency sends FREQuency:STOP, in Hz. Clamped to
// 10 mHz-15 MHz — see SetSweepStartFrequency (page 171).
func (fg *Device) SetSweepStopFrequency(f float64) error {
	if f < 10e-3 {
		f = 10e-3
	}
	if f > 15_000_000 {
		f = 15_000_000
	}
	return fg.Write(fmt.Sprintf("FREQ:STOP %f", f))
}

// GetSweepStopFrequency sends FREQuency:STOP? and returns the sweep stop
// frequency, in Hz (page 171).
func (fg *Device) GetSweepStopFrequency() (float64, error) {
	return fg.queryFloat("FREQ:STOP?")
}

// SetSweepTime sends SWEep:TIME to set the number of seconds to sweep from
// the start to the stop frequency. Clamped to 0.001-500 seconds (page 172).
func (fg *Device) SetSweepTime(f float64) error {
	if f < 0.001 {
		f = 0.001
	}
	if f > 500 {
		f = 500
	}
	return fg.Write(fmt.Sprintf("SWE:TIME %f", f))
}

// GetSweepTime sends SWEep:TIME? and returns the sweep time, in seconds
// (page 172).
func (fg *Device) GetSweepTime() (float64, error) {
	return fg.queryFloat("SWE:TIME?")
}

// SetSweepModeLinear sends SWEep:SPACing LINear (page 172).
func (fg *Device) SetSweepModeLinear() error {
	return fg.Write("SWE:SPAC LIN")
}

// SetSweepModeLogarithmic sends SWEep:SPACing LOGarithmic (page 172).
func (fg *Device) SetSweepModeLogarithmic() error {
	return fg.Write("SWE:SPAC LOG")
}

// GetSweepMode sends SWEep:SPACing? and returns "LIN" or "LOG" (page 172).
func (fg *Device) GetSweepMode() (string, error) {
	return fg.WriteRead("SWE:SPAC?")
}

// --- Triggering (pages 132, 165) ---

// SetTriggerSource sends TRIGger:SOURce to select where sweep and burst
// triggers come from (page 165).
func (fg *Device) SetTriggerSource(s TriggerSource) error {
	return fg.Write(fmt.Sprintf("TRIG:SOUR %s", triggerSourceNames[s]))
}

// GetTriggerSource sends TRIGger:SOURce? and returns the selected trigger
// source (page 165).
func (fg *Device) GetTriggerSource() (TriggerSource, error) {
	response, err := fg.WriteRead("TRIG:SOUR?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(triggerSourceNames[:], response)
	if err != nil {
		return 0, err
	}
	return TriggerSource(i), nil
}

// SetTriggerSlope sends TRIGger:SLOPe to select which edge of an external
// trigger signal fires — POSitive if rising is true, NEGative otherwise
// (page 132, SCPI Command Summary; no dedicated detail section in the
// manual beyond the summary entry).
func (fg *Device) SetTriggerSlope(rising bool) error {
	slope := "NEG"
	if rising {
		slope = "POS"
	}
	return fg.Write(fmt.Sprintf("TRIG:SLOP %s", slope))
}

// GetTriggerSlope sends TRIGger:SLOPe? and returns true if the trigger
// slope is set to POSitive (page 132).
func (fg *Device) GetTriggerSlope() (bool, error) {
	response, err := fg.WriteRead("TRIG:SLOP?")
	if err != nil {
		return false, err
	}
	return response == "POS", nil
}

// Trigger sends *TRG, a software (bus) trigger for burst or sweep when
// TriggerBus is the selected trigger source (page 132).
func (fg *Device) Trigger() error {
	return fg.Write("*TRG")
}

// --- Amplitude Modulation (pages 155-156) ---

// SetAMDepth sends AM:DEPTh to set the internal modulation depth, in
// percent. Clamped to 0-120% (page 155).
func (fg *Device) SetAMDepth(percent float64) error {
	if percent < 0 {
		percent = 0
	}
	if percent > 120 {
		percent = 120
	}
	return fg.Write(fmt.Sprintf("AM:DEPT %f", percent))
}

// GetAMDepth sends AM:DEPTh? and returns the modulation depth, in percent
// (page 155).
func (fg *Device) GetAMDepth() (float64, error) {
	return fg.queryFloat("AM:DEPT?")
}

// SetAMInternalFunction sends AM:INTernal:FUNCtion to select the shape of
// the internal modulating waveform. Used only when AMSourceBoth is
// selected (page 155).
func (fg *Device) SetAMInternalFunction(w Waveform) error {
	return fg.Write(fmt.Sprintf("AM:INT:FUNC %s", waveformNames[w]))
}

// GetAMInternalFunction sends AM:INTernal:FUNCtion? and returns the shape
// of the internal modulating waveform (page 155).
func (fg *Device) GetAMInternalFunction() (Waveform, error) {
	response, err := fg.WriteRead("AM:INT:FUNC?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(waveformNames[:], response)
	if err != nil {
		return 0, err
	}
	return Waveform(i), nil
}

// SetAMInternalFrequency sends AM:INTernal:FREQuency, in Hz. Clamped to
// 0.01-20000 Hz (page 155).
func (fg *Device) SetAMInternalFrequency(f float64) error {
	if f < 0.01 {
		f = 0.01
	}
	if f > 20_000 {
		f = 20_000
	}
	return fg.Write(fmt.Sprintf("AM:INT:FREQ %f", f))
}

// GetAMInternalFrequency sends AM:INTernal:FREQuency? and returns the
// modulating frequency, in Hz (page 155).
func (fg *Device) GetAMInternalFrequency() (float64, error) {
	return fg.queryFloat("AM:INT:FREQ?")
}

// SetAMSource sends AM:SOURce to select the modulating signal source. The
// external source is always enabled; AMSourceBoth additionally enables and
// adds the internal modulating signal (page 156).
func (fg *Device) SetAMSource(s AMSource) error {
	return fg.Write(fmt.Sprintf("AM:SOUR %s", amSourceNames[s]))
}

// GetAMSource sends AM:SOURce? and returns the selected modulating source
// (page 156).
func (fg *Device) GetAMSource() (AMSource, error) {
	response, err := fg.WriteRead("AM:SOUR?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(amSourceNames[:], response)
	if err != nil {
		return 0, err
	}
	return AMSource(i), nil
}

// SetAMState sends AM:STATe to enable or disable AM. Enabling it disables
// any other active modulation mode (page 156).
func (fg *Device) SetAMState(state bool) error {
	return fg.Write(fmt.Sprintf("AM:STAT %s", onOff(state)))
}

// GetAMState sends AM:STATe? and returns whether AM is enabled (page 156).
func (fg *Device) GetAMState() (bool, error) {
	return fg.queryBool("AM:STAT?")
}

// --- Frequency Modulation (pages 158-159) ---

// SetFMDeviation sends FM:DEViation to set the peak frequency deviation,
// in Hz. Clamped to 0.01-7,500,000 Hz (page 158).
func (fg *Device) SetFMDeviation(f float64) error {
	if f < 0.01 {
		f = 0.01
	}
	if f > 7_500_000 {
		f = 7_500_000
	}
	return fg.Write(fmt.Sprintf("FM:DEV %f", f))
}

// GetFMDeviation sends FM:DEViation? and returns the peak frequency
// deviation, in Hz (page 158).
func (fg *Device) GetFMDeviation() (float64, error) {
	return fg.queryFloat("FM:DEV?")
}

// SetFMInternalFunction sends FM:INTernal:FUNCtion to select the shape of
// the modulating waveform (page 159).
func (fg *Device) SetFMInternalFunction(w Waveform) error {
	return fg.Write(fmt.Sprintf("FM:INT:FUNC %s", waveformNames[w]))
}

// GetFMInternalFunction sends FM:INTernal:FUNCtion? and returns the shape
// of the modulating waveform (page 159).
func (fg *Device) GetFMInternalFunction() (Waveform, error) {
	response, err := fg.WriteRead("FM:INT:FUNC?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(waveformNames[:], response)
	if err != nil {
		return 0, err
	}
	return Waveform(i), nil
}

// SetFMInternalFrequency sends FM:INTernal:FREQuency, in Hz. Clamped to
// 0.01-10000 Hz (page 159).
func (fg *Device) SetFMInternalFrequency(f float64) error {
	if f < 0.01 {
		f = 0.01
	}
	if f > 10_000 {
		f = 10_000
	}
	return fg.Write(fmt.Sprintf("FM:INT:FREQ %f", f))
}

// GetFMInternalFrequency sends FM:INTernal:FREQuency? and returns the
// modulating frequency, in Hz (page 159).
func (fg *Device) GetFMInternalFrequency() (float64, error) {
	return fg.queryFloat("FM:INT:FREQ?")
}

// SetFMState sends FM:STATe to enable or disable FM. Enabling it disables
// any other active modulation mode (page 159).
func (fg *Device) SetFMState(state bool) error {
	return fg.Write(fmt.Sprintf("FM:STAT %s", onOff(state)))
}

// GetFMState sends FM:STATe? and returns whether FM is enabled (page 159).
func (fg *Device) GetFMState() (bool, error) {
	return fg.queryBool("FM:STAT?")
}

// --- Burst Modulation (pages 162-166) ---

// SetBurstCount sends BM:NCYCles to set the number of cycles output per
// triggered burst. Clamped to 1-50,000 cycles; infinite burst count
// (BM:NCYC INF) isn't exposed by this method — send it via Write (page 162).
func (fg *Device) SetBurstCount(n int) error {
	if n < 1 {
		n = 1
	}
	if n > 50_000 {
		n = 50_000
	}
	return fg.Write(fmt.Sprintf("BM:NCYC %d", n))
}

// GetBurstCount sends BM:NCYCles? and returns the burst count (page 162).
func (fg *Device) GetBurstCount() (int, error) {
	return fg.queryInt("BM:NCYC?")
}

// SetBurstPhase sends BM:PHASe to set the starting phase of the burst, in
// degrees. Clamped to ±360 degrees (page 163).
func (fg *Device) SetBurstPhase(degrees float64) error {
	if degrees < -360 {
		degrees = -360
	}
	if degrees > 360 {
		degrees = 360
	}
	return fg.Write(fmt.Sprintf("BM:PHAS %f", degrees))
}

// GetBurstPhase sends BM:PHASe? and returns the starting phase, in degrees
// (page 163).
func (fg *Device) GetBurstPhase() (float64, error) {
	return fg.queryFloat("BM:PHAS?")
}

// SetBurstInternalRate sends BM:INTernal:RATE to set the frequency at
// which internally-triggered bursts are generated, in Hz. Clamped to
// 0.01-50000 Hz. Ignored unless the trigger source is internal (page 164).
func (fg *Device) SetBurstInternalRate(f float64) error {
	if f < 0.01 {
		f = 0.01
	}
	if f > 50_000 {
		f = 50_000
	}
	return fg.Write(fmt.Sprintf("BM:INT:RATE %f", f))
}

// GetBurstInternalRate sends BM:INTernal:RATE? and returns the internal
// burst rate, in Hz (page 164).
func (fg *Device) GetBurstInternalRate() (float64, error) {
	return fg.queryFloat("BM:INT:RATE?")
}

// SetBurstSource sends BM:SOURce to select internal (triggered burst mode)
// or external (gated burst mode) burst source (page 164).
func (fg *Device) SetBurstSource(s Source) error {
	return fg.Write(fmt.Sprintf("BM:SOUR %s", sourceNames[s]))
}

// GetBurstSource sends BM:SOURce? and returns the selected burst source
// (page 164).
func (fg *Device) GetBurstSource() (Source, error) {
	response, err := fg.WriteRead("BM:SOUR?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(sourceNames[:], response)
	if err != nil {
		return 0, err
	}
	return Source(i), nil
}

// SetBurstState sends BM:STATe to enable or disable burst modulation.
// Enabling it disables any other active modulation mode (page 165).
func (fg *Device) SetBurstState(state bool) error {
	return fg.Write(fmt.Sprintf("BM:STAT %s", onOff(state)))
}

// GetBurstState sends BM:STATe? and returns whether burst modulation is
// enabled (page 165).
func (fg *Device) GetBurstState() (bool, error) {
	return fg.queryBool("BM:STAT?")
}

// --- Frequency-Shift Keying (FSK) Modulation (pages 168-169) ---

// SetFSKFrequency sends FSKey:FREQuency to set the "hop" frequency, in Hz.
// Clamped to 10 mHz-15 MHz, the manual's hop-frequency range (page 168;
// the range itself is stated in Chapter 3's FSK section).
func (fg *Device) SetFSKFrequency(f float64) error {
	if f < 10e-3 {
		f = 10e-3
	}
	if f > 15_000_000 {
		f = 15_000_000
	}
	return fg.Write(fmt.Sprintf("FSK:FREQ %f", f))
}

// GetFSKFrequency sends FSKey:FREQuency? and returns the hop frequency, in
// Hz (page 168).
func (fg *Device) GetFSKFrequency() (float64, error) {
	return fg.queryFloat("FSK:FREQ?")
}

// SetFSKInternalRate sends FSKey:INTernal:RATE to set the rate at which
// the output shifts between the carrier and hop frequency, in Hz. Clamped
// to 0.01-50000 Hz. Ignored when the FSK source is external (page 168).
func (fg *Device) SetFSKInternalRate(f float64) error {
	if f < 0.01 {
		f = 0.01
	}
	if f > 50_000 {
		f = 50_000
	}
	return fg.Write(fmt.Sprintf("FSK:INT:RATE %f", f))
}

// GetFSKInternalRate sends FSKey:INTernal:RATE? and returns the FSK rate,
// in Hz (page 168).
func (fg *Device) GetFSKInternalRate() (float64, error) {
	return fg.queryFloat("FSK:INT:RATE?")
}

// SetFSKSource sends FSKey:SOURce to select internal or external FSK
// source (page 169).
func (fg *Device) SetFSKSource(s Source) error {
	return fg.Write(fmt.Sprintf("FSK:SOUR %s", sourceNames[s]))
}

// GetFSKSource sends FSKey:SOURce? and returns the selected FSK source
// (page 169).
func (fg *Device) GetFSKSource() (Source, error) {
	response, err := fg.WriteRead("FSK:SOUR?")
	if err != nil {
		return 0, err
	}
	i, err := lookupIndex(sourceNames[:], response)
	if err != nil {
		return 0, err
	}
	return Source(i), nil
}

// SetFSKState sends FSKey:STATe to enable or disable FSK modulation.
// Enabling it disables any other active modulation mode (page 169).
func (fg *Device) SetFSKState(state bool) error {
	return fg.Write(fmt.Sprintf("FSK:STAT %s", onOff(state)))
}

// GetFSKState sends FSKey:STATe? and returns whether FSK modulation is
// enabled (page 169).
func (fg *Device) GetFSKState() (bool, error) {
	return fg.queryBool("FSK:STAT?")
}

// --- Arbitrary Waveforms (pages 176-185) ---

// SetUserArbitraryWaveformToDefaultArbitraryWaveform sends FUNCtion:USER
// to select one of the five built-in arbitrary waveforms. This selects the
// waveform but does not output it — call SetWaveform(User) afterward
// (page 176).
func (fg *Device) SetUserArbitraryWaveformToDefaultArbitraryWaveform(waveform DefaultArbitraryWaveform) error {
	return fg.Write(fmt.Sprintf("FUNC:USER %s", defaultArbitraryWaveformNames[waveform]))
}

// SetUserArbitraryWaveformToNamedArbitraryWaveform sends FUNCtion:USER to
// select a user-defined arbitrary waveform (or "VOLATILE" for the waveform
// currently downloaded to volatile memory). This selects the waveform but
// does not output it — call SetWaveform(User) afterward (page 176).
func (fg *Device) SetUserArbitraryWaveformToNamedArbitraryWaveform(name string) error {
	return fg.Write(fmt.Sprintf("FUNC:USER %s", name))
}

// GetUserArbitraryWaveform sends FUNCtion:USER? and returns the currently
// selected arbitrary waveform name (page 176).
func (fg *Device) GetUserArbitraryWaveform() (string, error) {
	return fg.WriteRead("FUNC:USER?")
}

// GetDataCat sends DATA:CATalog? and returns a comma-separated, quoted
// list of every waveform currently in memory — the five built-in
// waveforms, "VOLATILE" if one is downloaded, and any user-defined
// waveforms in non-volatile memory (page 182).
func (fg *Device) GetDataCat() (string, error) {
	return fg.WriteRead("DATA:CAT?")
}

// GetNonVolatileDataCat sends DATA:NVOLatile:CATalog? and returns a
// comma-separated, quoted list of user-defined waveforms in non-volatile
// memory (page 184).
func (fg *Device) GetNonVolatileDataCat() (string, error) {
	return fg.WriteRead("DATA:NVOL:CAT?")
}

// GetNonVolatileDataFree sends DATA:NVOLatile:FREE? and returns the number
// of free non-volatile waveform memory slots, 0-4 (page 185).
func (fg *Device) GetNonVolatileDataFree() (int, error) {
	return fg.queryInt("DATA:NVOL:FREE?")
}

// GetArbitraryWaveformAverage sends DATA:ATTRibute:AVERage? and returns
// the arithmetic average of the named waveform's data points. name may be
// empty to query the currently active waveform (page 181).
func (fg *Device) GetArbitraryWaveformAverage(name string) (float64, error) {
	return fg.queryFloat(withOptionalArg("DATA:ATTR:AVER?", name))
}

// GetArbitraryWaveformCrestFactor sends DATA:ATTRibute:CFACtor? and
// returns the ratio of the peak value to the RMS value of the named
// waveform's data points. name may be empty to query the currently active
// waveform (page 181).
func (fg *Device) GetArbitraryWaveformCrestFactor(name string) (float64, error) {
	return fg.queryFloat(withOptionalArg("DATA:ATTR:CFAC?", name))
}

// GetArbitraryWaveformPoints sends DATA:ATTRibute:POINts? and returns the
// number of points in the named waveform, 8-16000. name may be empty to
// query the currently active waveform (page 181).
func (fg *Device) GetArbitraryWaveformPoints(name string) (int, error) {
	return fg.queryInt(withOptionalArg("DATA:ATTR:POIN?", name))
}

// GetArbitraryWaveformPeakToPeak sends DATA:ATTRibute:PTPeak? and returns
// the peak-to-peak value of the named waveform's data points as a fraction
// of the DAC's full range, between 0 and 1.0: data spanning -1 to +1 reads
// 1.0, so it is half the data's own peak-to-peak (checked on the
// instrument, 2026-12-14: data from -0.965 to +0.965 read 0.9648). name
// may be empty to query the currently active waveform (page 181).
func (fg *Device) GetArbitraryWaveformPeakToPeak(name string) (float64, error) {
	return fg.queryFloat(withOptionalArg("DATA:ATTR:PTP?", name))
}

// WriteArrayToVolatileMemoryDAC sends DATA:DAC VOLATILE to download binary
// integer values (-2047 to +2047, the 12-bit DAC's full range) into
// volatile memory, between 8 and 16,000 points (page 179).
func (fg *Device) WriteArrayToVolatileMemoryDAC(data []int) error {
	command := "DATA:DAC VOLATILE, "
	if len(data) < 8 {
		return fmt.Errorf("data array must have at least 8 elements")
	}
	if len(data) > 16000 {
		return fmt.Errorf("data array must have at most 16000 elements")
	}

	for i, v := range data {
		if v > 2047 || v < -2047 {
			return fmt.Errorf("data array element at index %d is out of range: %d", i, v)
		} else {
			if i > 0 && i < len(data) {
				command += ", "
			}
			command += fmt.Sprintf("%d", v)
		}
	}
	err := fg.Write(command)
	if err != nil {
		return err
	}
	return nil

}

// WriteArrayToVolatileMemory sends DATA VOLATILE to download
// floating-point values (-1 to +1) into volatile memory, between 8 and
// 16,000 points (page 178). Values go with 4 decimals: the 33120A maps
// ±1 onto its 12-bit DAC's ±2047, so 0.0001 is a tenth of a DAC step.
// (Up to v0.1.1 they went with 3, about 2 DAC steps, costing ~1 bit.)
// For exact DAC codes, use WriteArrayToVolatileMemoryDAC.
func (fg *Device) WriteArrayToVolatileMemory(data []float64) error {
	command, err := volatileDataCommand(data)
	if err != nil {
		return err
	}
	return fg.Write(command)
}

// arbDecimals is how many decimals DATA VOLATILE values carry.
const arbDecimals = 4

// volatileDataCommand builds the DATA VOLATILE command for data.
func volatileDataCommand(data []float64) (string, error) {
	if len(data) < 8 {
		return "", fmt.Errorf("data array must have at least 8 elements")
	}
	if len(data) > 16000 {
		return "", fmt.Errorf("data array must have at most 16000 elements")
	}
	var b strings.Builder
	b.WriteString("DATA VOLATILE, ")
	for i, v := range data {
		if v > 1 || v < -1 || math.IsNaN(v) {
			return "", fmt.Errorf("data array element at index %d is out of range: %g", i, v)
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.FormatFloat(v, 'f', arbDecimals, 64))
	}
	return b.String(), nil
}

// WriteArrayToNonVolatileMemory sends DATA:COPY to copy the waveform
// currently in volatile memory to the given name in non-volatile memory.
// The source is always volatile memory — there's no other source to
// specify (page 182).
func (fg *Device) WriteArrayToNonVolatileMemory(name string) error {
	if len(name) > 8 {
		return fmt.Errorf("name must be at most 8 characters")
	}
	command := fmt.Sprintf("DATA:COPY %s", name)
	return fg.Write(command)
}

// DeleteNamedArbitraryWaveform sends DATA:DELete to remove one waveform —
// the one in volatile memory, or a user-defined waveform in non-volatile
// memory (page 183).
func (fg *Device) DeleteNamedArbitraryWaveform(name string) error {
	if len(name) > 8 {
		return fmt.Errorf("name must be at most 8 characters")
	}
	command := fmt.Sprintf("DATA:DEL %s", name)
	return fg.Write(command)
}

// DeleteAllArbitraryWaveforms sends DATA:DELete:ALL to remove the waveform
// in volatile memory and every user-defined waveform in non-volatile
// memory. The five built-in waveforms are never deleted (page 184).
func (fg *Device) DeleteAllArbitraryWaveforms() error {
	return fg.Write("DATA:DEL:ALL")
}

// --- System ---

// GetError sends SYSTem:ERRor? and returns the oldest error in the error
// queue, or "+0,No error" if the queue is empty.
func (fg *Device) GetError() (string, error) {
	return fg.WriteRead("SYST:ERR?")
}

// --- Low-level I/O ---

// Write sends an arbitrary command string to the function generator.
func (fg *Device) Write(command string) error {
	return fg.gpib.Write(command)
}

// WriteRead sends command and returns the function generator's response.
func (fg *Device) WriteRead(command string) (string, error) {
	if err := fg.gpib.Write(command); err != nil {
		return "", err
	}
	return fg.gpib.Read()
}

// Close takes the underlying GPIB device offline. Safe to call even if New
// never succeeded.
func (fg *Device) Close() error {
	return fg.gpib.Close()
}

// queryFloat sends command and parses the response as a float64.
func (fg *Device) queryFloat(command string) (float64, error) {
	response, err := fg.WriteRead(command)
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(response, 64)
	if err != nil {
		return 0, fmt.Errorf("hp33120a: parsing %q response %q: %w", command, response, err)
	}
	return value, nil
}

// queryInt sends command and parses the response as an integer, tolerating
// the scientific-notation format some non-reading queries may return it in.
func (fg *Device) queryInt(command string) (int, error) {
	value, err := fg.queryFloat(command)
	if err != nil {
		return 0, err
	}
	return int(math.Round(value)), nil
}

// queryBool sends command and treats a non-zero numeric response as true.
func (fg *Device) queryBool(command string) (bool, error) {
	value, err := fg.queryFloat(command)
	if err != nil {
		return false, err
	}
	return value != 0, nil
}

// onOff renders a bool as the ON/OFF token most boolean SCPI parameters
// expect.
func onOff(state bool) string {
	if state {
		return "ON"
	}
	return "OFF"
}

// withOptionalArg appends arg to base, space-separated, unless arg is
// empty — for query commands whose trailing parameter is optional.
func withOptionalArg(base, arg string) string {
	if arg == "" {
		return base
	}
	return fmt.Sprintf("%s %s", base, arg)
}
