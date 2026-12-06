package config

import (
	"maps"
	"reflect"
)

/*
 * TakeChanges writes into c the fields in which next differs from c, and
 * only those (1.6.0). The brain changes its settings under its lock and
 * keeps them with this, so a change writes the fields it changed and leaves
 * every other field untouched in memory: a part of the program reading one
 * field, the name or the skill folders, is not written over by a change to
 * a group of tools. Replacing the whole value did that.
 *
 * Every exported field is compared; the unexported ones are named here,
 * and TestTakeChangesKnowsEveryUnexportedField fails when one is added.
 */
func (c *Config) TakeChanges(next Config) {
	live := reflect.ValueOf(c).Elem()
	want := reflect.ValueOf(next)
	kind := live.Type()

	for i := 0; i < kind.NumField(); i++ {
		if !kind.Field(i).IsExported() {
			continue
		}

		if !reflect.DeepEqual(live.Field(i).Interface(), want.Field(i).Interface()) {
			live.Field(i).Set(want.Field(i))
		}
	}

	if c.anthropicInFile != next.anthropicInFile {
		c.anthropicInFile = next.anthropicInFile
	}

	if !maps.Equal(c.fromFile, next.fromFile) {
		c.fromFile = next.fromFile
	}
}
