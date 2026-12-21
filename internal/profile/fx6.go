package profile

// fx6 is the global effect commands of firmware 6.6.5, in the order
// edit+left/right cycles them, read from a Model:02 on a step without an
// instrument. Commands of the step's instrument type come on top.
var fx6 = []FXCommand{
	{"ARP", "ARP INTERVALS:0,0"},
	{"ARC", "ARP CFG:UP(+0 OCT): 0 TICKS"},
	{"CHA", "CHANCE TO LEFT:0% RIGHT 0%"},
	{"DEL", "DELAY STEP:0 STEPS 0 TICKS"},
	{"GRV", "GROOVE:00"},
	{"HOP", "HOP TO NEXT PHRASE ROW:00"},
	{"RND", "RANDOM 1ST DIGIT:0 SECOND:0"},
	{"RNL", "RANDOM NOTE:+0 INST:+0"},
	{"RET", "RETRIG:OFF"},
	{"REP", "REP VALUE:+0.00"},
	{"RTO", "REPEAT HOLD AT:0"},
	{"NTH", "NTH: RESET COUNTER"},
	{"PSL", "SLIDE NOTE:0 STEPS 0 TICKS"},
	{"PBN", "BEND NOTE:00.00"},
	{"PVB", "VIBRATO SPEED:0 DEPTH:0"},
	{"PVX", "VIBRATO SPEED:0 DEPTH:0"},
	{"SCA", "TRACK KEY:C SCALE:CHROMATIC"},
	{"SCG", "GLOBAL KEY:C SCALE:CHROMATIC"},
	{"SED", "RANDOM SEED:00"},
	{"SNG", "SONG HOP:0"},
	{"TBL", "TABLE:00"},
	{"THO", "TABLE HOP:00"},
	{"TIC", "TABLE SPEED:NOTE INCREMENT"},
	{"TBX", "AUX TABLE:STOP"},
	{"TPO", "TEMPO:0 BPM"},
	{"TSP", "GLOBAL TRANSP.:0"},
	{"GGR", "GLOBAL GROOVE:00"},
	{"RMX", "RMX PLAY:0 ON TRACKS 12------"},
	{"INS", "00:MACROSYN"},
	{"NXT", "00:MACROSYN"},
	{"KIL", "KILL NOTE:0 STEPS 0 TICKS"},
	{"OFF", "NOTE OFF:0 STEPS 0 TICKS"},
	{"MTT", "MICROTIME:0 TICKS"},
	{"VMV", "MIX VOLUME:00"},
	{"VMX", "MODFX VOLUME:00"},
	{"VDE", "DELAY VOLUME:00"},
	{"VRE", "REVERB VOLUME:00"},
	{"VIN", "INPUT VOLUME:00"},
	{"USB", "USB INPUT VOLUME:00"},
	{"EQI", "EQ BANK (INST):00"},
	{"EQM", "EQ BANK (MIX):00"},
	{"VT1", "TRACK 1 VOLUME:00"},
	{"VT2", "TRACK 2 VOLUME:00"},
	{"VT3", "TRACK 3 VOLUME:00"},
	{"VT4", "TRACK 4 VOLUME:00"},
	{"VT5", "TRACK 5 VOLUME:00"},
	{"VT6", "TRACK 6 VOLUME:00"},
	{"VT7", "TRACK 7 VOLUME:00"},
	{"VT8", "TRACK 8 VOLUME:00"},
	{"XMT", "MODFX TYPE:CHORUS"},
	{"XMM", "MODFX MOD DEPTH:00"},
	{"XMF", "MODFX MOD FREQ:00"},
	{"XMW", "MODFX WIDTH:00"},
	{"XMR", "MODFX REVERB:00"},
	{"XDT", "DELAY TIME:00"},
	{"XDF", "DELAY FEEDBACK:00"},
	{"XDW", "DELAY WIDTH:00"},
	{"XDR", "DELAY REVERB:00"},
	{"XRS", "REVERB SIZE:00"},
	{"XRD", "REVERB DECAY:00"},
	{"XRM", "REVERB MOD DEPTH:00"},
	{"XRF", "REVERB MOD FREQ:00"},
	{"XRW", "REVERB WIDTH:00"},
	{"XRH", "REVERB SHIMMER:00"},
	{"XRZ", "REVERB FREEZE:00"},
	{"IMX", "INPUT MODFX SEND:00"},
	{"IDE", "INPUT DELAY SEND:00"},
	{"IRE", "INPUT REVERB SEND:00"},
	{"VI2", "INPUT2 VOLUME:00"},
	{"IM2", "INPUT2 MODFX SEND:00"},
	{"ID2", "INPUT2 DELAY SEND:00"},
	{"IR2", "INPUT2 REVERB SEND:00"},
	{"DJC", "DJ FILTER CUTOFF:00"},
	{"DJR", "DJ FILTER RES:00"},
	{"DJT", "DJ FILTER TYPE: LP:HP"},
	{"OTT", "OTT MIX:00"},
	{"OTC", "OTT COLOR:-100%"},
	{"OTI", "OTT TIME:10%"},
}

// songFX6 are the commands of firmware 6.6.5 that act on the whole song:
// the tempo, the global transpose, groove and scale, and the mixer and
// effect commands (VMV to OTI, the third group of edit+left/right).
func songFX6() []string {
	out := []string{"TPO", "TSP", "GGR", "SCG"}
	mixer := false
	for _, c := range fx6 {
		mixer = mixer || c.Name == "VMV"
		if mixer {
			out = append(out, c.Name)
		}
	}
	return out
}
