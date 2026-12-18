#!/usr/bin/env python3
"""Generate cmd/testdata/pve-api-<version>-subset.json from the official schema.

The command tests in package cmd validate every request their mock server
receives against this subset of the Proxmox VE API schema. Regenerate it
instead of editing it by hand:

    curl -o /tmp/apidoc/apidoc.js https://pve.proxmox.com/pve-docs/api-viewer/apidoc.js
    python3 -I scripts/pve_api_subset.py /tmp/apidoc/apidoc.js \
        cmd/testdata/pve-api-9.3.1-subset.json --version 9.3.1 \
        --last-modified "<Last-Modified header of apidoc.js>"

The endpoint list is taken from the existing output file (pass --add PATH to
include more). The script reads only the downloaded schema file and never
talks to a cluster.
"""

import argparse
import json
import os

SOURCE = "https://pve.proxmox.com/pve-docs/api-viewer/apidoc.js"

# Facts the published JSON schema does not express, each with its source.
OVERRIDES = {
    # pve-storage src/PVE/API2/Storage/Config.pm, update: resolve_type reads
    # the type of the existing storage and "if (!defined($type)) { $type =
    # $scfg->{type} }", so "type" may be omitted on PUT.
    ("/storage/{storage}", "PUT", "type"): {"required": False},
}


def load_schema(path):
    with open(path, encoding="utf-8") as handle:
        source = handle.read()
    schema, _ = json.JSONDecoder().raw_decode(source[source.index("["):])
    return schema


def slim(properties):
    out = {}
    for name, spec in (properties or {}).items():
        entry = {"type": spec.get("type")}
        if not spec.get("optional", 0):
            entry["required"] = True
        if spec.get("enum"):
            entry["enum"] = spec["enum"]
        out[name] = entry
    return out


def flatten(parameters):
    """Base parameters, oneOf variants and the property that selects one."""
    base, variants = {}, {}

    def discriminator(part):
        name = part.get("type-property")
        if not name:
            return None
        schema = part.get("type-property-schema") or {}
        derived = "Automatically determined" in (schema.get("description") or "")
        base[name] = {"type": schema.get("type")}
        if not derived:
            base[name]["required"] = True
        if schema.get("enum"):
            base[name]["enum"] = schema["enum"]
        return name

    base.update(slim(parameters.get("properties")))
    type_property = discriminator(parameters)
    for part in parameters.get("allOf") or []:
        base.update(slim(part.get("properties")))
        type_property = discriminator(part) or type_property
        for variant in part.get("oneOf") or []:
            variants.setdefault(variant.get("instance-type", "?"), {}).update(slim(variant.get("properties")))
    for variant in parameters.get("oneOf") or []:
        variants.setdefault(variant.get("instance-type", "?"), {}).update(slim(variant.get("properties")))
    return base, variants, type_property


def index(schema):
    result = {}

    def walk(nodes):
        for node in nodes:
            for method, info in (node.get("info") or {}).items():
                base, variants, type_property = flatten(info.get("parameters") or {})
                entry = {"params": base, "returns": (info.get("returns") or {}).get("type") or "null"}
                if variants:
                    entry["variants"] = variants
                if type_property:
                    entry["type_property"] = type_property
                result.setdefault(node["path"], {})[method] = entry
            walk(node.get("children") or [])

    walk(schema)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("apidoc")
    parser.add_argument("output")
    parser.add_argument("--version", required=True, help="Proxmox VE version the schema belongs to")
    parser.add_argument("--last-modified", default="", help="Last-Modified header of apidoc.js")
    parser.add_argument("--add", action="append", default=[], help="Schema path to include")
    args = parser.parse_args()

    full = index(load_schema(args.apidoc))
    wanted = set(args.add)
    if os.path.exists(args.output):
        with open(args.output, encoding="utf-8") as handle:
            wanted |= set(json.load(handle)["endpoints"])
    missing = sorted(path for path in wanted if path not in full)
    if missing:
        raise SystemExit("not in the schema: " + ", ".join(missing))

    endpoints = {path: full[path] for path in sorted(wanted)}
    applied = []
    for (path, method, name), change in OVERRIDES.items():
        if path in endpoints and method in endpoints[path]:
            param = endpoints[path][method]["params"].setdefault(name, {})
            if change.get("required") is False:
                param.pop("required", None)
            applied.append("%s %s %s" % (method, path, name))

    document = {
        "source": SOURCE,
        "source_last_modified": args.last_modified,
        "pve_version": args.version,
        "generator": "scripts/pve_api_subset.py",
        "overrides": applied,
        "note": "Subset of the official Proxmox VE API schema for the endpoints pvecli calls. "
                "Generated: descriptions and formats dropped; required = not optional; variants "
                "come from oneOf/allOf; returns = type of data in the response; overrides are "
                "documented in the generator. Do not edit.",
        "endpoints": endpoints,
    }
    with open(args.output, "w", encoding="utf-8") as handle:
        json.dump(document, handle, indent=1, sort_keys=True)
        handle.write("\n")
    print("%d paths, overrides: %s" % (len(endpoints), ", ".join(applied) or "none"))


if __name__ == "__main__":
    main()
