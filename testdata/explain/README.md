# Explanations

Each `.txt` file has the golden case in its first line, the query in its second, and then what `internal/explain` answers.

They were written by the program. Each line under "History" was then checked against the reference's own states in `testdata/golden/<case>/steps`: that each name and link in the history is absent before the step and present after it, or the reverse; that merges are in `consolidated_into`; that Terraform's graph has the dependency named in 06; and that the attributes named in 09, 11 and 13 say what the explanation claims. The dumps show no more than whole steps, so the handler named in step 10 was not checked this way. Nor were the "since" lines of the links below the history; they sum up histories of links, like those in 06, 07, 09 and 13.

A change in the wording is a reason to change these files. A change in the steps or names is not, unless the graph has changed too.
