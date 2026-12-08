package config

import (
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// After TakeChanges the settings are the new ones, in every field, the
// unexported ones included.
func TestTakeChangesTakesEveryField(t *testing.T) {
	c := Default()
	c.fromFile = map[string]string{"A": "1"}

	next := c
	fillEveryField(t, reflect.ValueOf(&next).Elem())
	next.anthropicInFile = "in the file"
	next.fromFile = map[string]string{"A": "2", "B": "3"}

	c.TakeChanges(next)

	if !reflect.DeepEqual(c, next) {
		t.Fatalf("TakeChanges left fields behind:\n got %+v\nwant %+v", c, next)
	}
}

// Only what changed is taken. Whether an unchanged field is written at all
// shows under the race detector only: the brain's concurrency tests read
// other fields while a group is switched (configwrites_test.go there).
func TestTakeChangesTakesOnlyWhatChanged(t *testing.T) {
	c := Default()
	c.Extras = []string{"computer"}

	next := c
	next.ExtrasOff = []string{"computer"}
	next.Extras = nil

	c.TakeChanges(next)

	if c.Name != Default().Name {
		t.Fatal("the name changed")
	}

	if len(c.Extras) != 0 || strings.Join(c.ExtrasOff, ",") != "computer" {
		t.Fatalf("on %v, off %v", c.Extras, c.ExtrasOff)
	}
}

// A new unexported field must be added to TakeChanges by hand: reflection
// cannot set it.
func TestTakeChangesKnowsEveryUnexportedField(t *testing.T) {
	var names []string

	kind := reflect.TypeOf(Config{})
	for i := 0; i < kind.NumField(); i++ {
		if !kind.Field(i).IsExported() {
			names = append(names, kind.Field(i).Name)
		}
	}

	sort.Strings(names)

	if got := strings.Join(names, ","); got != "anthropicInFile,fromFile" {
		t.Fatalf("config.Config's unexported fields are %s: handle the new one in TakeChanges and list it here", got)
	}
}

// fillEveryField gives every exported field a value it does not have by
// default.
func fillEveryField(t *testing.T, v reflect.Value) {
	t.Helper()

	for i := 0; i < v.NumField(); i++ {
		if !v.Type().Field(i).IsExported() {
			continue
		}

		f := v.Field(i)
		name := v.Type().Field(i).Name

		switch f.Kind() {
		case reflect.String:
			f.SetString(f.String() + "changed " + name)
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Int, reflect.Int64, reflect.Int32:
			f.SetInt(f.Int() + 7)
		case reflect.Float64, reflect.Float32:
			f.SetFloat(f.Float() + 0.25)
		case reflect.Slice:
			if f.Type().Elem().Kind() != reflect.String {
				t.Fatalf("%s: a slice of %s; teach fillEveryField", name, f.Type().Elem())
			}

			f.Set(reflect.ValueOf([]string{"changed " + name}))
		case reflect.Map:
			m := reflect.MakeMap(f.Type())
			if f.Type().Key().Kind() != reflect.String || f.Type().Elem().Kind() != reflect.String {
				t.Fatalf("%s: a map of %s; teach fillEveryField", name, f.Type())
			}

			m.SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf("changed "+name))
			f.Set(m)
		default:
			t.Fatalf("%s: kind %s; teach fillEveryField (%s)", name, f.Kind(), strconv.Quote(f.Type().String()))
		}
	}
}
