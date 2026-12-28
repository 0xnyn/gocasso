# AI suggestions: differences from TerraVision

The user side is in [AI suggestions](../../docs/workflows/ai/suggestions.md).

## Differences from TerraVision 0.60

- **The model cannot change the graph.** TerraVision applies `remove`, `disconnect`, `update` and any `add` from the model's reply.
- **Saved files are checked against the current diagram** before use.
- **Actors.** Only those are offered that have an icon and are not in the diagram yet. TerraVision offers `tv_azure_users` and `tv_gcp_internet`, which have none. The on-premises boxes for Azure and Google Cloud are not offered either: an arrow from a box means that the resource is inside it. An arrow must start at the actor.
- **A long README no longer pushes out the comments.** If the context is too long, each part is shortened on its own, and comments on resources have priority. If it is not, it is the same as TerraVision's, except for secrets.
- **Secrets are removed**, and a README that is a link to a file outside the project is not read.
- **Indentation is not repaired.** A block that is indented as a whole is moved; a reply whose keys start in different columns is refused, as guessing can change its meaning.
- **Failures are treated alike.** TerraVision stops if the check at the start fails, but only warns if the same happens later.
- **Your annotations are not applied a second time**, and their `fontsize` and `iconsize` stay.
- **Ollama** can be configured, and the limit on the reply applies to it.
