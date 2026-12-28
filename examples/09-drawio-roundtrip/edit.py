#!/usr/bin/env python3
"""Stands in for a person who edits the diagram in draw.io.

usage: edit.py BEFORE.drawio EDITED.drawio

It makes the changes that draw.io would save: moves the bucket, colours the
database, gives the server another label, and adds a note.
"""

import sys
import xml.etree.ElementTree as ET

tree = ET.parse(sys.argv[1])
page = tree.getroot().find("diagram/mxGraphModel/root")
cell = {c.get("id"): c for c in page.iter() if c.get("id")}

# Drag the bucket 40 down.
place = cell["resource:aws_s3_bucket.invoices"].find("mxGeometry")
place.set("y", str(float(place.get("y")) + 40))

# Fill the database in another colour.
database = cell["resource:aws_rds_postgres.orders"]
database.set("style", database.get("style").replace("fillColor=#C925D1", "fillColor=#0B5CAD"))

# Double-click the server and type.
cell["resource:aws_instance.api"].set("value", "API, owned by team Orders")

# Draw a yellow note beside the cloud.
note = ET.SubElement(page, "mxCell", {
    "id": "note-1", "value": "Audited in March", "parent": "1", "vertex": "1",
    "style": "shape=note;whiteSpace=wrap;html=1;size=14;fillColor=#FFF2CC;strokeColor=#D6B656;fontSize=17;",
})
cloud = cell["cloud"].find("mxGeometry")
beside = float(cloud.get("x")) + float(cloud.get("width")) + 40
ET.SubElement(note, "mxGeometry", {
    "x": str(beside), "y": "300", "width": "150", "height": "80", "as": "geometry",
})

tree.write(sys.argv[2], encoding="unicode")
