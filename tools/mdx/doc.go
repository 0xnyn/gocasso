// Package mdx writes the parts of a documentation page that Mintlify, which
// parses every page of docs/ as MDX, wants in a certain form: the frontmatter,
// comments that a reader does not see, and prose that holds characters which
// mean something in MDX. The generators of pages use it, so that what they
// write is what "tools/mintlify/convert.py --lint" accepts.
//
// It imports the standard library only.
package mdx
