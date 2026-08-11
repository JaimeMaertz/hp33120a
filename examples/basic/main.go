// Command basic demonstrates opening an HP 33120A function generator and
// outputting a sine wave.
package main

import (
	"fmt"
	"log"

	"github.com/JaimeMaertz/hp33120a"
)

func main() {
	fg, err := hp33120a.New("function generator", 10)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer fg.Close()

	id, err := fg.GetID()
	if err != nil {
		log.Fatalf("get id: %v", err)
	}
	fmt.Println("ID:", id)

	if err := fg.SetWaveform(hp33120a.Sinusoid); err != nil {
		log.Fatalf("set waveform: %v", err)
	}
	if err := fg.SetFrequency(1000); err != nil {
		log.Fatalf("set frequency: %v", err)
	}
	if err := fg.SetVoltage(1); err != nil {
		log.Fatalf("set voltage: %v", err)
	}

	frequency, err := fg.GetFrequency()
	if err != nil {
		log.Fatalf("get frequency: %v", err)
	}
	fmt.Printf("Frequency: %g Hz\n", frequency)
}
