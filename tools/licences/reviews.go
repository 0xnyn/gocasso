package main

import "embed"

// texts are licence texts that belong in the notices but are not in the module
// that they are for. Each is a copy from the project it is named after.
//
//go:embed texts/*.txt
var texts embed.FS

// review is what somebody saw when they looked at a module.
type review struct {
	// saw are the licences that recognise finds in the module, sorted. If that
	// changes, the module has to be looked at again.
	saw string
	// contains names files of the module and something that must be in them.
	contains map[string]string
	licence  string // an SPDX expression for all of it
	facts    string // for section 4.1
	// files are more files of the module to print.
	files []string
	extra []extraText
}

type extraText struct{ title, file string }

// reviewed returns the modules whose licence cannot be told from one text.
func reviewed() map[string]review {
	return map[string]review{
		"github.com/d2lang/elk-go": {
			saw:      "Apache-2.0 BSD-3-Clause EPL-2.0",
			contains: map[string]string{"NOTICE.md": "SPDX-License-Identifier: EPL-2.0\n"},
			licence:  "EPL-2.0 AND Apache-2.0 AND BSD-3-Clause AND SunPro",
			facts: "a layout engine, a port of the Eclipse Layout Kernel (ELK). Its files say `SPDX-License-Identifier: EPL-2.0`. " +
				"Under the EPL-2.0 a work can be combined with GPL code if its authors named the GPL as a \"Secondary License\". " +
				"elk-go's `NOTICE.md` says that ELK 0.12.0 and ELK.js 0.12.0 \"also declare the GPL-3.0-or-later secondary-license option\"; for elk-go itself it declares only EPL-2.0. " +
				"The FSF's [licence list](https://www.gnu.org/licenses/license-list.html#EPL2) calls the EPL-2.0 without that designation incompatible with the GPL. " +
				"The EPL-2.0 asks distributors of a program to say where its source is: <https://github.com/d2lang/elk-go>, at the version above. gocasso uses it unmodified, for `--layout elk`, only with the build tag `elk`.",
			extra: []extraText{{"github.com/d2lang/elk-go, internal/javacompat/jsmath.go", "sunpro-fdlibm.txt"}},
		},
		"github.com/goccy/go-graphviz": {
			saw: "MIT",
			contains: map[string]string{
				"graphviz.version":               "12.1.2",
				"internal/wasm/build/Dockerfile": "expat-2.6.3.tar.gz",
			},
			licence: "MIT AND EPL-1.0, and others",
			facts: "the module's only licence text is MIT, for its Go code. It also contains `graphviz.wasm`, a compiled copy of Graphviz 12.1.2 with Expat 2.6.3 and the C library of wasi-sdk 24, for which it has no notices; the texts below come from those projects. " +
				"Graphviz 12.1.2 is under the EPL-1.0, which has no provision for secondary licences. The FSF's [licence list](https://www.gnu.org/licenses/license-list.html#EPL) calls it incompatible with the GPL. " +
				"The source of Graphviz is at <https://gitlab.com/graphviz/graphviz/-/tree/12.1.2>, that of the build at <https://github.com/goccy/go-graphviz>. gocasso uses the module unmodified, for `--layout graphviz`, only with the build tag `graphvizwasm`.",
			extra: []extraText{
				{"Graphviz 12.1.2, in github.com/goccy/go-graphviz", "graphviz-12.1.2.txt"},
				{"Expat 2.6.3, in github.com/goccy/go-graphviz", "expat-2.6.3.txt"},
				{"wasi-libc of wasi-sdk 24, in github.com/goccy/go-graphviz", "wasi-libc.txt"},
			},
		},
		"github.com/golang/freetype": {
			saw:     "FTL GPL",
			licence: "FTL OR GPL-2.0-or-later",
			facts: "a choice of the FreeType License, below, and the GPL, version 2 or later. The FreeType License asks for a credit in the documentation: " +
				"portions of this software are copyright © 2010 The FreeType Project (<https://www.freetype.org>). All rights reserved. " +
				"The FSF's licence list calls it compatible with the GPL version 3 and not with version 2.",
			files: []string{"licenses/ftl.txt"},
		},
		"github.com/go-text/typesetting": {
			saw:     "BSD-3-Clause MIT Unlicense",
			licence: "(Unlicense OR BSD-3-Clause) AND MIT AND MIT-Modern-Variant",
			facts: "the package `harfbuzz` is a port of [HarfBuzz](https://github.com/harfbuzz/harfbuzz). The module has the MIT licence of the port's author, and in single files the copyright lines of HarfBuzz, " +
				"but not HarfBuzz's own licence (\"Old MIT\", SPDX `MIT-Modern-Variant`), which is below. All of these are permissive.",
			extra: []extraText{{"HarfBuzz, in github.com/go-text/typesetting", "harfbuzz.txt"}},
		},
		"github.com/modelcontextprotocol/go-sdk": {
			saw:     "Apache-2.0 CC-BY-4.0 MIT",
			licence: "Apache-2.0 AND MIT",
			facts: "in transition from the MIT licence to the Apache licence 2.0; which one a line of code is under depends on who wrote it. " +
				"The CC-BY-4.0 in its licence file is for its documentation, which is not in the binary. All of these are permissive.",
		},
	}
}
