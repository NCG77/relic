package main

import (
	"fmt"
	"strings"
)

type flagKind int

const (
	flagKindBool flagKind = iota
	flagKindString
	flagKindStringSlice
)

type flagDef struct {
	canonical   string
	kind        flagKind
	boolTarget  *bool
	strTarget   *string
	sliceTarget *[]string
	boolFn      func() error
	strFn       func(string) error
}

// flagSet is a zero-dependency CLI flag parser supporting --flag value,
// --flag=value, short aliases, repeatable value flags, -- end-of-flags
// markers, -h/--help anywhere before --, and explicit flag-presence tracking.
type flagSet struct {
	byName map[string]*flagDef
	seen   map[string]bool
}

func newFlagSet() *flagSet {
	return &flagSet{
		byName: make(map[string]*flagDef),
		seen:   make(map[string]bool),
	}
}

func (fs *flagSet) register(def *flagDef, names []string) {
	if len(names) == 0 {
		panic("flagSet: at least one flag name is required")
	}
	def.canonical = names[0]
	for _, name := range names {
		fs.byName[name] = def
	}
}

func (fs *flagSet) Bool(target *bool, names ...string) {
	fs.register(&flagDef{kind: flagKindBool, boolTarget: target}, names)
}

func (fs *flagSet) BoolFunc(fn func() error, names ...string) {
	fs.register(&flagDef{kind: flagKindBool, boolFn: fn}, names)
}

func (fs *flagSet) String(target *string, names ...string) {
	fs.register(&flagDef{kind: flagKindString, strTarget: target}, names)
}

func (fs *flagSet) StringSlice(target *[]string, names ...string) {
	fs.register(&flagDef{kind: flagKindStringSlice, sliceTarget: target}, names)
}

func (fs *flagSet) StringFunc(fn func(string) error, names ...string) {
	fs.register(&flagDef{kind: flagKindString, strFn: fn}, names)
}

// Seen reports whether the flag identified by any of its registered names was
// explicitly provided on the command line.
func (fs *flagSet) Seen(name string) bool {
	if def, ok := fs.byName[name]; ok {
		return fs.seen[def.canonical]
	}
	return fs.seen[name]
}

// Parse parses args according to the registered flags, returning positional
// arguments, whether -h/--help was requested before --, and any parse error.
func (fs *flagSet) Parse(args []string) ([]string, bool, error) {
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if isHelpFlag(arg) {
			return nil, true, nil
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			name := arg
			hasEq := false
			eqVal := ""
			if idx := strings.IndexByte(arg, '='); idx >= 0 {
				name = arg[:idx]
				eqVal = arg[idx+1:]
				hasEq = true
			}

			def, ok := fs.byName[name]
			if !ok {
				return nil, false, fmt.Errorf("unknown flag %q", arg)
			}

			if def.kind == flagKindBool {
				if hasEq {
					return nil, false, fmt.Errorf("flag %s does not take a value", name)
				}
				fs.seen[def.canonical] = true
				if def.boolTarget != nil {
					*def.boolTarget = true
				}
				if def.boolFn != nil {
					if err := def.boolFn(); err != nil {
						return nil, false, err
					}
				}
				continue
			}

			var val string
			if hasEq {
				if strings.TrimSpace(eqVal) == "" {
					return nil, false, fmt.Errorf("flag %s= requires a non-empty value", name)
				}
				val = eqVal
			} else {
				if i+1 >= len(args) {
					return nil, false, fmt.Errorf("flag %s requires a value", name)
				}
				i++
				val = args[i]
				if strings.TrimSpace(val) == "" {
					return nil, false, fmt.Errorf("flag %s requires a non-empty value", name)
				}
			}

			fs.seen[def.canonical] = true
			if def.strTarget != nil {
				*def.strTarget = val
			}
			if def.sliceTarget != nil {
				*def.sliceTarget = append(*def.sliceTarget, val)
			}
			if def.strFn != nil {
				if err := def.strFn(val); err != nil {
					return nil, false, err
				}
			}
			continue
		}

		positional = append(positional, arg)
	}

	return positional, false, nil
}

func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help"
}
