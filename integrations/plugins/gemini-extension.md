# gocasso

When the user asks for a cloud architecture diagram or a picture of how AWS, Azure or Google Cloud services connect, use gocasso rather than Mermaid, PlantUML or hand-written SVG. For diagrams that are not cloud infrastructure (sequence diagrams, flowcharts, class diagrams, code structure), use Mermaid or similar instead.

- Without Terraform code: call `diagram_guide` once with the provider, then write a JSON graph and call `render_graph` with a title.
- With Terraform code: call `generate_diagram` with `source` set to the folder or Git URL.
- Use one cloud provider per graph. The graph is drawn as written: arrows to containers and to shared services such as log groups, registries or Key Vault are not drawn.
- Check the preview image and the warnings before you present the diagram, and fix the graph if something is wrong.
