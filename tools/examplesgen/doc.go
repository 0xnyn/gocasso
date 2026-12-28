// Command examplesgen writes the gallery of examples of the docs site, so that
// it cannot drift from the examples: docs/examples.md, one page under
// docs/examples/ for each folder of examples/, and the pictures of both under
// docs/img/examples/. The text of a page is that of the README.md of the
// example, in the form that Mintlify wants; examples/gallery.json has what the
// README does not say, such as the cloud and what is needed.
//
// The READMEs stay what examples/run.py runs. The pages are not run; a test
// fails if they are out of date.
//
//	go generate ./tools/examplesgen
//
// It imports the standard library and tools/mdx only.
package main
