# Ticket sales on Google Cloud, from Terraform

A load balancer, web servers in two zones of one subnetwork, a job server in another, Cloud SQL, Pub/Sub, Cloud Storage and NAT. It plans **without a Google Cloud account**.

![Ticket sales: a load balancer in front of machines in two zones](output/ticketing.png)

## Run it

You need Terraform 1.4 or later, or OpenTofu, and a network for the Google provider.

<!-- needs: terraform -->
```sh
gocasso draw --source examples/03-terraform-gcp --mockcreds \
  --format png,svg --scale 1 --outfile examples/03-terraform-gcp/output/ticketing.png
```

## What to look at

- **Zones are in the subnetwork**, not around it as on AWS, because a subnetwork on Google Cloud spans the zones of its region.
- **The load balancer is a box.** Google Cloud builds one from five resources, and the chain through them is the way of a request.
- **Arrows from the machines to Cloud SQL**: an arrow points from what uses something to what it uses. TerraVision often draws the reverse, and so does `--correction KW-03=off`; [example 10](../10-corrections-and-compat) shows the difference.

## What the annotation file adds

[terravision.yml](terravision.yml) sets the title and puts two things right:

- The machines are in instance groups, one for each zone, made with `for_each`. gocasso cannot tell which of them the backend service means, says so in a warning, and draws no link. The file draws the arrows to the machines instead, and leaves the groups out.
- gocasso, like TerraVision, assumes a logging sink for every machine. There is none in the code, so the file removes it.
