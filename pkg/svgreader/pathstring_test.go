package svgreader

import "testing"

func TestPathCommandsToString(t *testing.T) {
	cmds := []PathCommand{{Cmd: 'M', Args: []float64{10, 20.5}}, {Cmd: 'L', Args: []float64{0, -1}}, {Cmd: 'Z'}}
	if got, want := PathCommandsToString(cmds), "M 10 20.5 L 0 -1 Z"; got != want {
		t.Errorf("PathCommandsToString = %q, want %q", got, want)
	}
	if got := PathCommandsToString(nil); got != "" {
		t.Errorf("PathCommandsToString(nil) = %q, want empty", got)
	}
}
