package entity

import (
	"errors"
	"testing"
)

func TestTransition(t *testing.T) {
	for _, tc := range []struct {
		from, to Status
		changed  bool
		wantErr  error
	}{
		{Pending, Confirmed, true, nil}, {Pending, Cancelled, true, nil},
		{Confirmed, Confirmed, false, nil}, {Cancelled, Cancelled, false, nil},
		{Confirmed, Cancelled, false, ErrTransition}, {Cancelled, Confirmed, false, ErrTransition},
		{Pending, Pending, false, ErrTransition}, {Pending, "other", false, ErrTransition},
	} {
		t.Run(string(tc.from)+"_to_"+string(tc.to), func(t *testing.T) {
			t.Parallel()
			o := Order{Status: tc.from}
			changed, err := o.Transition(tc.to)
			want := tc.from
			if tc.changed {
				want = tc.to
			}
			if changed != tc.changed || !errors.Is(err, tc.wantErr) || o.Status != want {
				t.Fatalf("changed=%v err=%v status=%s", changed, err, o.Status)
			}
		})
	}
}
