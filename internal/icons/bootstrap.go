//go:build rulesgen

package icons

// tools/rulesgen imports this package for its types and is built with the
// rulesgen tag, so that it also compiles while the files it writes are missing
// or out of date.

func awsTable() *Table          { return nil }
func azureTable() *Table        { return nil }
func gcpTable() *Table          { return nil }
func commonDefaults() *Defaults { return nil }
