// Package pardispatch implements pure scheduling decisions for the
// central dispatch (中枢) T3 memory-accounting pass.
//
// It touches no network, no processes — given jobs, machine states, and a
// parallel cap it returns which jobs may start now and which must wait,
// together with a per-job reason.
package pardispatch

// Job is a single unit of work requesting a slot on a given machine/card.
type Job struct {
	ID      string
	Machine string
	Card    string
	NeedGB  float64
}

// MachineState describes the current memory + busy-card view of one machine.
type MachineState struct {
	Name      string
	MemFreeGB float64
	BusyCards map[string]bool
}

// Decision is the verdict for a batch of jobs.
//
// Start / Wait are disjoint; Reasons holds an entry only for the jobs that
// were made to wait.
type Decision struct {
	Start   []string
	Wait    []string
	Reasons map[string]string
}

// Decide applies the admission rules in order for each job and returns the
// verdict. Memory is deducted from the target machine as jobs are admitted,
// so a machine's free memory shrinks within this single call.
//
// Rules (first failure wins ⇒ the job goes to Wait with the matching reason):
//
//  1. machine not in states                    ⇒ "machine_unknown"
//  2. NeedGB > machine free memory             ⇒ "insufficient_memory"
//  3. another job already admitted on the same (machine, card) ⇒ "same_card_serial"
//  4. the card is reported busy                ⇒ "card_busy"
//  5. parallel cap reached (>0)                ⇒ "parallel_limit"
func Decide(jobs []Job, states []MachineState, parallelMax int) Decision {
	free := make(map[string]float64)
	busyCards := make(map[string]map[string]bool)
	seen := make(map[string]bool)

	for _, s := range states {
		free[s.Name] = s.MemFreeGB
		busyCards[s.Name] = s.BusyCards
		seen[s.Name] = true
	}

	admitted := make(map[string]bool)  // admitted job IDs
	usedCards := make(map[string]bool) // (machine,card) pairs already running

	d := Decision{
		Start:   []string{},
		Wait:    []string{},
		Reasons: map[string]string{},
	}

	for _, j := range jobs {
		if !seen[j.Machine] {
			d.Wait = append(d.Wait, j.ID)
			d.Reasons[j.ID] = "machine_unknown"
			continue
		}

		if j.NeedGB > free[j.Machine] {
			d.Wait = append(d.Wait, j.ID)
			d.Reasons[j.ID] = "insufficient_memory"
			continue
		}

		cardKey := j.Machine + "/" + j.Card
		if admitted[j.ID] || usedCards[cardKey] {
			d.Wait = append(d.Wait, j.ID)
			d.Reasons[j.ID] = "same_card_serial"
			continue
		}

		if busyCards[j.Machine][j.Card] {
			d.Wait = append(d.Wait, j.ID)
			d.Reasons[j.ID] = "card_busy"
			continue
		}

		if parallelMax > 0 && len(d.Start) >= parallelMax {
			d.Wait = append(d.Wait, j.ID)
			d.Reasons[j.ID] = "parallel_limit"
			continue
		}

		// Admit: deduct memory and reserve the card for this call.
		free[j.Machine] -= j.NeedGB
		usedCards[cardKey] = true
		admitted[j.ID] = true
		d.Start = append(d.Start, j.ID)
	}

	return d
}
