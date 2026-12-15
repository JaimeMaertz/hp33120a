# hp33120a

A Go driver for the **HP 33120A function generator / arbitrary waveform generator**, built on top of [`github.com/JaimeMaertz/gpib`](https://github.com/JaimeMaertz/gpib) — so it inherits that package's properties: no cgo, Windows only.

Command mnemonics and response formats follow the *HP 33120A Function Generator/Arbitrary Waveform Generator User's Guide* (HP part no. 33120-90005), Chapter 4 — Remote Interface Reference.

## Requirements

- Windows
- [NI-488.2 driver](https://www.ni.com/en/support/downloads/drivers/download.ni-488-2.html) installed
- An HP 33120A on the GPIB bus

## Install

```
go get github.com/JaimeMaertz/hp33120a
```

## Usage

```go
fg, err := hp33120a.New("function generator", 10)
if err != nil {
    log.Fatal(err)
}
defer fg.Close()

fg.SetWaveform(hp33120a.Sinusoid)
fg.SetFrequency(1000)
fg.SetVoltage(1)
```

See [`examples/basic`](examples/basic) for a complete program.

## API

`New` opens the function generator and confirms it responds to `*IDN?`.

- **Output configuration** — `SetWaveform`/`GetWaveform`, `SetFrequency`/`GetFrequency`, `SetDutyCycle`/`GetDutyCycle` (square wave only), `SetVoltage`/`GetVoltage`, `SetVoltageUnit`/`GetVoltageUnit` (Vpp/Vrms/dBm), `SetDCVoltageOffset`/`GetDCVoltageOffset`, `SetOutputTermination50`/`SetOutputTerminationHighZ`/`GetOutputTermination`, `SetSyncOutput`/`GetSyncOutput`.
- **Instrument state** — `SaveState`/`RecallState`/`DeleteState` (4 memory slots, 0-3).
- **Frequency sweep** — `SetSweepState`/`GetSweepState`, `SetSweepStartFrequency`/`GetSweepStartFrequency`, `SetSweepStopFrequency`/`GetSweepStopFrequency`, `SetSweepTime`/`GetSweepTime`, `SetSweepModeLinear`/`SetSweepModeLogarithmic`/`GetSweepMode`.
- **Triggering** (sweep and burst) — `SetTriggerSource`/`GetTriggerSource`, `SetTriggerSlope`/`GetTriggerSlope`, `Trigger` (software/bus trigger).
- **AM modulation** — `SetAMDepth`/`GetAMDepth`, `SetAMInternalFunction`/`GetAMInternalFunction`, `SetAMInternalFrequency`/`GetAMInternalFrequency`, `SetAMSource`/`GetAMSource`, `SetAMState`/`GetAMState`.
- **FM modulation** — `SetFMDeviation`/`GetFMDeviation`, `SetFMInternalFunction`/`GetFMInternalFunction`, `SetFMInternalFrequency`/`GetFMInternalFrequency`, `SetFMState`/`GetFMState`.
- **Burst modulation** — `SetBurstCount`/`GetBurstCount`, `SetBurstPhase`/`GetBurstPhase`, `SetBurstInternalRate`/`GetBurstInternalRate`, `SetBurstSource`/`GetBurstSource`, `SetBurstState`/`GetBurstState`.
- **FSK modulation** — `SetFSKFrequency`/`GetFSKFrequency`, `SetFSKInternalRate`/`GetFSKInternalRate`, `SetFSKSource`/`GetFSKSource`, `SetFSKState`/`GetFSKState`.
- **Arbitrary waveforms** — `SetUserArbitraryWaveformToDefaultArbitraryWaveform`/`SetUserArbitraryWaveformToNamedArbitraryWaveform`/`GetUserArbitraryWaveform` select which waveform is active (call `SetWaveform(User)` afterward to actually output it); `WriteArrayToVolatileMemory`/`WriteArrayToVolatileMemoryDAC` download waveform data; `WriteArrayToNonVolatileMemory` copies it to one of 4 non-volatile slots; `GetDataCat`/`GetNonVolatileDataCat`/`GetNonVolatileDataFree` list what's stored; `GetArbitraryWaveformAverage`/`GetArbitraryWaveformCrestFactor`/`GetArbitraryWaveformPoints`/`GetArbitraryWaveformPeakToPeak` query a waveform's data (pass `""` for the currently active one); `DeleteNamedArbitraryWaveform`/`DeleteAllArbitraryWaveforms` remove stored waveforms.
- `GetID` sends `*IDN?`. `GetError` sends `SYSTem:ERRor?` to read the oldest queued error.

Only one modulation mode (AM/FM/burst/FSK/sweep) can be active at a time — enabling one disables whichever was active before.

## Known limitations

- **Not safe for concurrent use** — same as the underlying `gpib.Device`.
- **Tested on hardware.** On 2026-12-14 every method except `SaveState`, `RecallState`, `DeleteState` and `DeleteAllArbitraryWaveforms` was run on a real 33120A, each setting read back by the driver and by a raw query with the error queue clean; AM, FM, FSK, sweep, burst, bus trigger, duty cycle, the four shapes, amplitude units and arbitrary-waveform upload were also checked on a scope and a 34401A. v0.1.1 was run on a real 33120A on 2026-12-12: the clamp fixes were confirmed by setting and reading back 1 mHz, a 50 mHz sweep start, −10 dBm, 15 Vpp and an 8 V offset open circuit, all exact. Earlier versions were used lightly with a real 33120A, and every command was cross-checked against the User's Guide. 
- **The offset is limited by the amplitude too:** |offset| ≤ 2 × Vpp, as well as |offset| + Vpp/2 ≤ 10 V open circuit (5 V into 50 Ω). Set the amplitude first. The instrument adjusts an offset that breaks either rule and reports −221.
- **`SetWaveform`/`GetWaveform` previously sent bare `FUNC`/`FUNC?`** instead of `FUNC:SHAP`/`FUNC:SHAP?`. `FUNCtion` has no standalone leaf command in the manual's command tree — every worked example uses the full `FUNC:SHAP` path. The old form would very likely have raised an "undefined header" error on real hardware, meaning the output function could never be selected at all. Fixed.
- **`SetDCVoltageOffset` previously clamped negative values to 0**, even though the manual explicitly allows a positive or negative offset. Since v0.1.1 it clamps to ±10 Vdc, the open-circuit limit (±5 Vdc into 50Ω, which the instrument enforces itself).
- **Frequency floors were 100 Hz before v0.1.1.** `SetFrequency` clamped anything below 100 Hz up to 100 Hz (the manual's floor is 100 µHz), and the sweep start/stop and FSK hop frequencies did the same (their floor is 10 mHz). Low-frequency requests silently came out at 100 Hz. Fixed.
- **`SetVoltage` clamped to 0-10 in every unit before v0.1.1**, so dBm values were rewritten (−10 dBm became 0 dBm, +20 dBm became +10 dBm), and open-circuit amplitudes above 10 Vpp were cut to 10. It is no longer clamped; the instrument adjusts an out-of-range amplitude and reports it in its error queue (`GetError`).
- **`WriteArrayToVolatileMemory`'s range-check error formatted a `float64` with `%d`**, producing a garbled value in the error message (e.g. `%!d(float64=1.5)`) instead of the actual out-of-range number. Fixed to `%g`.
- **`WriteArrayToVolatileMemory` rounded to 3 decimals before v0.1.2.** The instrument maps ±1 onto its 12-bit DAC's ±2047 codes, so 0.001 is about 2 codes: up to a whole code of error, roughly one bit lost. It sends 4 decimals now (within 0.1 code). `WriteArrayToVolatileMemoryDAC` takes the codes themselves.
- **v0.1.1 required `gpib` v0.1.0**, older than gpib's whole-reply read fix (v0.1.1), so a program using only this driver got the old read code. v0.1.2 requires gpib v0.1.1.
- **Numeric clamps are conservative, not per-function.** `SetFrequency`/`SetSweepStartFrequency`/`SetSweepStopFrequency`/`SetFSKFrequency` all clamp to the sine/square ceiling of 15 MHz (floors: 100 µHz for the carrier, 10 mHz for sweep start/stop and the FSK hop) regardless of the active waveform — triangle, ramp, and arbitrary waveforms have lower per-function maximums the instrument will further adjust to (with a `-221` "Settings conflict" error reported to the error queue, not a hard failure). Where a driver clamp exists, it is the widest legal value, so it never rewrites a request the instrument would accept.
- **`SetBurstCount` doesn't expose the `INFinity` burst count** — use `Write("BM:NCYC INF")` directly if you need continuous burst output.

## License

MIT — see [LICENSE](LICENSE).
