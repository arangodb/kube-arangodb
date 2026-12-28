//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package logging

import (
	"io"
	"sort"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

const TopicAll = "all"

type Config struct {
	Levels   map[string]Level
	Sampling bool
}

type Factory interface {
	Get(name string, opts ...func(*LoggerOptions)) Logger

	LogLevels() map[string]Level
	Configure(cfg Config)
	ApplyLogLevels(in map[string]Level)
	SetRoot(log zerolog.Logger)

	RegisterLogger(name string, level Level) bool
	RegisterAndGetLogger(name string, level Level, opts ...func(*LoggerOptions)) Logger

	RegisterWrappers(w ...Wrap)

	Names() []string
}

func NewDefaultFactory() Factory {
	return NewFactory(log.Logger)
}

func NewFactory(root zerolog.Logger) Factory {
	return &factory{
		root:     root,
		loggers:  map[string]*zerolog.Logger{},
		defaults: map[string]Level{},
		levels:   map[string]Level{},
	}
}

type factory struct {
	lock sync.Mutex

	root zerolog.Logger

	wrappers []Wrap

	loggers map[string]*zerolog.Logger

	defaults map[string]Level
	levels   map[string]Level

	samplingEnabled bool
}

func (f *factory) Names() []string {
	z := f.LogLevels()

	r := make([]string, 0, len(z))

	for k := range z {
		r = append(r, k)
	}

	sort.Strings(r)

	return r
}

func (f *factory) RegisterWrappers(w ...Wrap) {
	f.lock.Lock()
	defer f.lock.Unlock()

	f.wrappers = append(f.wrappers, w...)
}

type LoggerOptions struct {
	SamplingPeriod time.Duration

	Gate func() bool

	ErrorMapper func(err error) error
}

// WithErrorMapper changes the errors before they are added to a record, to keep parts of them out of the log
func WithErrorMapper(mapper func(err error) error) func(o *LoggerOptions) {
	return func(o *LoggerOptions) {
		o.ErrorMapper = mapper
	}
}

// WithGate makes the gate the only condition for writing a record: log levels and sampling do not apply.
// The gate is evaluated for each record.
func WithGate(gate func() bool) func(o *LoggerOptions) {
	return func(o *LoggerOptions) {
		o.Gate = gate
	}
}

func WithSamplingPeriod(p time.Duration) func(o *LoggerOptions) {
	return func(o *LoggerOptions) {
		o.SamplingPeriod = p
	}
}

func (f *factory) RegisterAndGetLogger(name string, level Level, opts ...func(*LoggerOptions)) Logger {
	f.RegisterLogger(name, level)
	return f.Get(name, opts...)
}

func (f *factory) SetRoot(log zerolog.Logger) {
	f.lock.Lock()
	defer f.lock.Unlock()

	f.root = log

	for k := range f.loggers {
		l := log.Level(f.loggers[k].GetLevel())
		f.loggers[k] = &l
	}
}

func (f *factory) Configure(cfg Config) {
	f.samplingEnabled = cfg.Sampling
	f.ApplyLogLevels(cfg.Levels)
}

func (f *factory) ApplyLogLevels(in map[string]Level) {
	f.lock.Lock()
	defer f.lock.Unlock()

	z := make(map[string]Level, len(in))

	for k, v := range in {
		z[k] = v
	}

	f.levels = z

	for k := range f.loggers {
		f.applyForLogger(k)
	}
}

func (f *factory) applyForLogger(name string) {
	if def, ok := f.levels[TopicAll]; ok {
		if ov, ok := f.levels[name]; ok {
			// override on logger level
			l := f.root.Level(zerolog.Level(ov))
			f.loggers[name] = &l
		} else {
			// override on global level
			l := f.root.Level(zerolog.Level(def))
			f.loggers[name] = &l
		}
	} else {
		if ov, ok := f.levels[name]; ok {
			// override on logger level
			l := f.root.Level(zerolog.Level(ov))
			f.loggers[name] = &l
		} else {
			// override on global level
			l := f.root.Level(zerolog.Level(f.defaults[name]))
			f.loggers[name] = &l
		}
	}
}

func (f *factory) RegisterLogger(name string, level Level) bool {
	f.lock.Lock()
	defer f.lock.Unlock()

	if _, ok := f.loggers[name]; ok {
		return false
	}

	f.defaults[name] = level
	f.applyForLogger(name)

	return true
}

func (f *factory) LogLevels() map[string]Level {
	f.lock.Lock()
	defer f.lock.Unlock()

	q := make(map[string]Level, len(f.loggers))

	for k, v := range f.loggers {
		q[k] = Level(v.GetLevel())
	}

	return q
}

func (f *factory) getLogger(name string) *zerolog.Logger {
	f.lock.Lock()
	defer f.lock.Unlock()

	l, ok := f.loggers[name]
	if ok {
		return l
	}

	return nil
}

func (f *factory) getGatedLogger(gate func() bool) *zerolog.Logger {
	level := zerolog.Disabled
	if gate() {
		level = zerolog.TraceLevel
	}

	f.lock.Lock()
	defer f.lock.Unlock()

	l := f.root.Level(level)
	return &l
}

func (f *factory) Get(name string, opts ...func(*LoggerOptions)) Logger {
	o := LoggerOptions{}
	for _, f := range opts {
		f(&o)
	}

	var sampler Sampler
	if f.samplingEnabled && o.Gate == nil {
		sampler = NewLogEventSampler(o.SamplingPeriod)
	}
	return &chain{
		logger: &logger{
			factory: f,
			name:    name,
			gate:    o.Gate,
			errors:  o.ErrorMapper,
		},
		sampler: sampler,
	}
}

type LoggerIO interface {
	io.Writer
}

type loggerIO struct {
	parent *chain

	caller func(l Logger, msg string)
}

func (l loggerIO) Write(p []byte) (n int, err error) {
	n = len(p)
	if n > 0 && p[n-1] == '\n' {
		// Trim CR added by stdlog.
		p = p[0 : n-1]
	}
	l.caller(l.parent, string(p))
	return
}

type Logger interface {
	Wrap(w Wrap) Logger
	WrapObj(w WrapObj) Logger

	Name() string

	Fields(fields interface{}) Logger
	Bool(key string, i bool) Logger
	Str(key, value string) Logger
	JSON(key string, value any) Logger
	Strs(key string, values ...string) Logger
	SinceStart(key string, start time.Time) Logger
	Err(err error) Logger
	Int(key string, i int) Logger
	Int32(key string, i int32) Logger
	Int64(key string, i int64) Logger
	Interface(key string, i interface{}) Logger
	Dur(key string, dur time.Duration) Logger
	Time(key string, time time.Time) Logger
	Stack() Logger

	Trace(msg string, args ...interface{})
	Debug(msg string, args ...interface{})
	Info(msg string, args ...interface{})
	Warn(msg string, args ...interface{})
	Error(msg string, args ...interface{})
	Fatal(msg string, args ...interface{})

	TraceIO() LoggerIO
	DebugIO() LoggerIO
	InfoIO() LoggerIO
	WarnIO() LoggerIO
	ErrorIO() LoggerIO
	FatalIO() LoggerIO

	LevelOutput(l Level, msg string, args ...interface{})

	Logger() *zerolog.Logger
}

func extractLevel(l Logger, level Level) func(msg string, args ...interface{}) {
	switch level {
	case Trace:
		return l.Trace
	case Debug:
		return l.Debug
	case Info:
		return l.Info
	case Warn:
		return l.Warn
	case Error:
		return l.Error
	case Fatal:
		return l.Fatal
	default:
		return func(msg string, args ...interface{}) {}
	}
}

type logger struct {
	factory *factory

	name string

	gate func() bool

	errors func(err error) error
}

func (l *logger) resolve() *zerolog.Logger {
	if l.gate != nil {
		return l.factory.getGatedLogger(l.gate)
	}

	return l.factory.getLogger(l.name)
}

type chain struct {
	*logger

	parent  *chain
	sampler Sampler
	wrap    Wrap
}

func (c *chain) Name() string {
	return c.name
}

func (c *chain) Fields(fields interface{}) Logger {
	return c.Wrap(func(in *zerolog.Event) *zerolog.Event {
		return in.Fields(fields)
	})
}

func (c *chain) LevelOutput(l Level, msg string, args ...interface{}) {
	extractLevel(c, l)(msg, args...)
}

func (c *chain) Logger() *zerolog.Logger {
	return util.NewType(c.resolve().With().Str("logger", c.name).Logger())
}

func (c *chain) Stack() Logger {
	return c.Wrap(func(in *zerolog.Event) *zerolog.Event {
		return in.Stack()
	})
}

func (c *chain) TraceIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Trace("%s", msg)
		},
	}
}

func (c *chain) DebugIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Debug("%s", msg)
		},
	}
}

func (c *chain) InfoIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Info("%s", msg)
		},
	}
}

func (c *chain) WarnIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Warn("%s", msg)
		},
	}
}

func (c *chain) ErrorIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Error("%s", msg)
		},
	}
}

func (c *chain) FatalIO() LoggerIO {
	return loggerIO{
		parent: c,
		caller: func(l Logger, msg string) {
			l.Fatal("%s", msg)
		},
	}
}

func (c *chain) Int64(key string, i int64) Logger {
	return c.Wrap(Int64(key, i))
}

func (c *chain) WrapObj(w WrapObj) Logger {
	return c.Wrap(w.WrapLogger)
}

func (c *chain) Bool(key string, i bool) Logger {
	return c.Wrap(Bool(key, i))
}

func (c *chain) Int32(key string, i int32) Logger {
	return c.Wrap(Int32(key, i))
}

func (c *chain) Time(key string, time time.Time) Logger {
	return c.Wrap(Time(key, time))
}

func (c *chain) Strs(key string, values ...string) Logger {
	return c.Wrap(Strs(key, values...))
}

func (c *chain) Dur(key string, dur time.Duration) Logger {
	return c.Wrap(Dur(key, dur))
}

func (c *chain) Int(key string, i int) Logger {
	return c.Wrap(Int(key, i))
}

func (c *chain) Interface(key string, i interface{}) Logger {
	return c.Wrap(Interface(key, i))
}

func (c *chain) JSON(key string, value any) Logger {
	return c.Wrap(JSON(key, value))
}

func (c *chain) Err(err error) Logger {
	if err == nil {
		return c
	}

	if c.errors != nil {
		err = c.errors(err)
	}

	return c.Wrap(Err(err))
}

func (c *chain) SinceStart(key string, start time.Time) Logger {
	return c.Wrap(SinceStart(key, start))
}

func (c *chain) Str(key, value string) Logger {
	return c.Wrap(Str(key, value))
}

func (c *chain) applyIfNeeded(level Level, msg string, args ...interface{}) {
	l := c.resolve()
	if l == nil {
		return
	}

	if c.sampler != nil && !c.sampler.Sample(level, msg, args...) {
		// skip duplicate event
		return
	}

	ev := WithLevel(l, level)
	if ev == nil {
		return
	}

	c.apply(ev).Msgf(msg, args...)
}

func (c *chain) apply(in *zerolog.Event) *zerolog.Event {
	if p := c.parent; c.parent != nil {
		in = p.apply(in)
	} else {
		// We are on root, check factory
		if w := c.factory.wrappers; len(w) > 0 {
			for id := range w {
				if w[id] == nil {
					continue
				}

				in = w[id](in)
			}
		}
	}

	if c.wrap != nil {
		return c.wrap(in)
	}

	return in
}

func (c *chain) Trace(msg string, args ...interface{}) {
	c.applyIfNeeded(Trace, msg, args...)
}

func (c *chain) Debug(msg string, args ...interface{}) {
	c.applyIfNeeded(Debug, msg, args...)
}

func (c *chain) Info(msg string, args ...interface{}) {
	c.applyIfNeeded(Info, msg, args...)
}

func (c *chain) Warn(msg string, args ...interface{}) {
	c.applyIfNeeded(Warn, msg, args...)
}

func (c *chain) Error(msg string, args ...interface{}) {
	c.applyIfNeeded(Error, msg, args...)
}

func (c *chain) Fatal(msg string, args ...interface{}) {
	c.applyIfNeeded(Fatal, msg, args...)
}

func (c *chain) Wrap(w Wrap) Logger {
	return &chain{
		logger: c.logger,
		parent: c,
		wrap:   w,
	}
}
