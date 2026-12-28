#!/usr/bin/env python
"""Dump the pinned TerraVision reference's rule tables as JSON.

Development tool, not part of the product. The Go tables in internal/rules and
internal/icons are generated from these files and tested against them
(project/planning/13-implementation-decisions.md, ID-3). From the repository root:

    UV_PROJECT_ENVIRONMENT=$PWD/.tools/oracle-060 uv run --frozen \\
        --project tools/oracle --extra ref-060 \\
        python tools/oracle/dumpconfig.py            # rewrite testdata/rules/reference
    ... python tools/oracle/dumpconfig.py --check    # exit 1 if they are stale

Values are read from the imported modules, not parsed out of the source, so
what is recorded is what the reference uses. The exceptions are tables local to
a function and inline literals: those are evaluated from the syntax tree, and
manifest.json records the file and line of each.

Dict insertion order and list order are the reference's own. Sets have no order
and are written sorted as {"$set": [...]}. Tuples are written as lists.
Constants are sorted by name and the keys of a handler entry have a fixed
order, because upstream's order there means nothing.

Nothing is left out silently. Every collection literal in the modules scanned
is either dumped or listed in IGNORED with a reason; one that is neither stops
the dump. So does a container class with an attribute this tool does not know.
"""

from __future__ import annotations

import argparse
import ast
import importlib
import inspect
import platform
import re
import sys
import types
from pathlib import Path
from typing import Any, Dict, Iterator, List, NamedTuple, Optional, Tuple

import yaml

from oracle import DEFAULT_REFERENCE, ROOT, describe_reference, dumps, encode, sha256

DEFAULT_OUT = ROOT / "testdata" / "rules" / "reference"
FORMAT = 1
PROVIDERS = ("aws", "azure", "gcp")

# Constants of a cloud_config module that are not dumped with the others:
# the handler entries have their own section, and SPECIAL_RESOURCES is
# computed from them.
HANDLER_CONSTANT = "RESOURCE_HANDLER_CONFIGS"
DERIVED_CONSTANT = "SPECIAL_RESOURCES"

# The keys of a handler entry are written in this order: the config files
# write them in several, which means nothing.
HANDLER_KEYS = (
    "description",
    "handler_execution_order",
    "additional_handler_function",
    "transformations",
)


# --------------------------------------------------------------------------
# Tables outside the config modules
# --------------------------------------------------------------------------


class Table(NamedTuple):
    """Where one table lives.

    attr:   a module attribute, read by importing the module.
    static: a module attribute, evaluated from the source because importing
            the module has side effects.
    local:  a variable assigned in a function.
    inline: a literal in a function with no name of its own, found by its
            first element; ``name`` is ours.
    """

    kind: str
    module: str
    name: str
    function: str = ""
    first: str = ""

    @property
    def key(self) -> str:
        return ".".join(p for p in (self.module, self.function, self.name) if p)


TABLES = [
    Table("attr", "provider_detector", "PROVIDER_PREFIXES"),
    Table("attr", "provider_detector", "TV_PROVIDER_PREFIXES"),
    Table("attr", "provider_detector", "SUPPORTED_PROVIDERS"),
    Table("static", "tfwrapper", "_RESOURCE_PREFIX"),
    Table("static", "mcp_service", "_TYPE_PREFIXES"),
    Table("local", "graphmaker", "EXCLUDED_DATA_SOURCE_TYPES", "inject_data_source_nodes"),
    Table("local", "graphmaker", "_SKIP_DS_TYPES", "_create_data_source_edges"),
    Table("inline", "graphmaker", "attributes", "_get_instance_count", "count"),
    Table("inline", "graphmaker", "attributes", "_identify_instance", "id"),
    Table("attr", "helpers", "output_sections"),
    Table("attr", "helpers", "DEFAULT_MAX_NODES"),
    Table("attr", "helpers", "SIMPLIFY_TIP_OVER"),
    Table("local", "helpers", "exts", "check_for_domain"),
    Table("attr", "helpers", "_CIDR_ATTRIBUTES"),
    Table("attr", "helpers", "_BRAND_CASING"),
    Table("attr", "helpers", "_PSEUDO_NODE_TITLES"),
    Table("attr", "helpers", "_REGION_TYPES"),
    Table("local", "helpers", "skip_keywords", "pretty_name"),
    Table("local", "helpers", "placeholders", "pretty_name"),
    Table("local", "helpers", "generic_types", "pretty_name"),
    Table("local", "helpers", "tier_words", "pretty_name"),
    Table("inline", "helpers", "characters", "cleanup", "\\"),
    Table("local", "helpers", "functions", "remove_terraform_functions.process_expression"),
    Table("local", "helpers", "INTENTIONAL_SHARED_RESOURCES", "validate_no_shared_connections"),
    Table("local", "helpers", "NON_DRAWABLE_RESOURCES", "validate_no_shared_connections"),
    Table("attr", "interpreter", "DATA_REPLACEMENTS"),
    Table("attr", "plan_resolver", "_HCL_FUNCTION_NAMES"),
    Table("inline", "plan_resolver", "attributes", "_resolve_reference", "id"),
    Table("inline", "resource_handlers_aws", "container_types", "handle_eks_cluster_grouping", "aws_vpc"),
    Table("inline", "resource_handlers_aws", "sources", "link_lb_to_ecs_services", "aws_lb."),
    Table("inline", "resource_handlers_aws", "variant_sources", "link_lb_to_ecs_services", "aws_alb."),
    Table("inline", "resource_handlers_aws", "attributes", "_collect_subnet_ids_from_meta", "subnets"),
    Table("attr", "resource_handlers_aws", "_DATABASE_PREFIXES"),
    Table("attr", "resource_handlers_aws", "_AURORA_PREFIXES"),
    Table("inline", "resource_handlers_aws", "attributes", "place_resources_in_subnets._meta", "id"),
    Table("inline", "resource_handlers_aws", "skipped_prefixes", "place_resources_in_subnets", "aws_az."),
    Table("inline", "resource_handlers_aws", "lb_types", "place_resources_in_subnets", "aws_lb"),
    Table("local", "resource_handlers_azure", "ZONAL_RESOURCE_TYPES", "create_zone_containers"),
    Table("inline", "resource_handlers_azure", "vm_types", "place_vms_in_subnets", "azurerm_virtual_machine"),
    Table("inline", "resource_transformers", "count_attributes", "insert_intermediate_node", "count"),
    Table("attr", "agentcore_project", "IDENTITY_PROVIDER_TYPES"),
    Table("attr", "agentcore_project", "CONNECTORS"),
    Table("attr", "agentcore_project", "BUILTIN_IDS"),
    Table("attr", "agentcore_project", "PROVIDERS"),
    Table("attr", "agentcore_project", "_AWS_HOSTS"),
    Table("attr", "agentcore_project", "_PROTOCOL_LABELS"),
    Table("attr", "agentcore_project", "_NAME_KEYS"),
    # The defaults for a provider whose config does not set its own
    Table("attr", "drawing", "BOX_LINK_MINIMUM"),
    Table("attr", "drawing", "BOX_LINK_SKIP"),
]

# Module-level strings of agentcore_project that name node types.
AGENTCORE_TYPES_KEY = "agentcore_project.TYPES"

DRAWIO_TABLES = [
    Table("attr", "drawio_emitter", "GROUP_SHAPE_MAP"),
    Table("attr", "drawio_emitter", "SIMPLE_GROUP_STYLE_MAP"),
    Table("attr", "drawio_emitter", "GROUP_CENTER_STYLE_MAP"),
    Table("attr", "drawio_emitter", "_AWS_SHAPE_OVERRIDES"),
    Table("attr", "drawio_emitter", "_ICON_TO_DRAWIO_SVG"),
    Table("attr", "drawio_emitter", "_LOGO_ICON_SIZES"),
    Table("attr", "drawio_emitter", "_DRAWIO_NODE_FOOTPRINT"),
]

# Modules with no provider rules in them, by reason.
UNSCANNED = {
    "gitlibs": "module sources and archives; no provider rules",
    "html_renderer": "page output",
    "llm": "AI prompts and backends",
    "mcp_server": "MCP tool texts",
    "mcp_service": "MCP results and texts, apart from _TYPE_PREFIXES, which is dumped",
    "mcp_view": "MCP page",
    "mockcreds": "placeholder credentials",
    "security_scan": "scanner output formats",
    "state_reader": "state file formats",
    "tgwrapper": "Terragrunt command lines",
    "xdot_parser": "Graphviz output format",
}

# Literals in the scanned modules that are not rule tables:
# "module.scope.name", or "module.scope[first string]" without a name.
IGNORED: Dict[str, str] = {
    "agentcore_project._add_node.meta": "metadata record",
    "annotations.SUPPORTED_ANNOTATION_FORMATS": "annotation file schema",
    "annotations._FLOW_KEYS": "annotation file schema",
    "annotations._STEP_KEYS": "annotation file schema",
    "annotations.GRAPH_ANNOTATION_KEYS": "graph file schema",
    "annotations.GRAPH_STRUCTURAL_KEYS": "graph file schema",
    "config_loader.PROVIDER_CONFIG_MODULES": "Python module names",
    "config_loader.SUPPORTED_PROVIDERS": "same as provider_detector.SUPPORTED_PROVIDERS",
    "config_loader.validate_config_module.required_attrs": "Python attribute names",
    "drawing._load_provider_resources.provider_packages": "Python module names",
    "drawing._draw_box_links.attrs": "layout code",
    "drawing._SIZE_TO_LABEL": "layout code",
    "drawing._add_legend_node.legend_style": "layout code",
    "drawing._build_diagram.title_style": "layout code",
    "drawing._build_diagram.footer_style": "layout code",
    "drawio_emitter.emit_drawio.style_parts": "draw.io style built in code",
    "drawio_emitter._build_node_style.parts": "draw.io style built in code",
    "drawio_emitter._build_class_to_alias_map[aws_]": "Python class scan",
    "fileparser.EXTRACT": "HCL block names",
    "graphmaker._synthesize_vpc_from_data_sources.vpc_meta": "metadata record",
    "helpers.DEPENDENCIES": "programs the reference needs installed",
    "helpers._attribute_value.views": "state keys",
    "helpers._windows_saved_path.keys": "Windows registry paths",
    "provider_detector.detect_providers.result": "result record",
    "resource_handlers.HANDLER_MODULES": "Python modules",
    "resource_handlers_aws.aws_handle_lb.views": "state keys",
    "resource_handlers_azure.create_vm_zone_containers[zone_id]": "metadata record",
    "resource_handlers_azure._search_text.views": "state keys",
    # Computed from the load balancer's own name, not constant
    "resource_handlers_aws.place_resources_in_subnets[aws_alb.]": "f-strings on the instance name",
    "tfwrapper._MISSING_VAR_PATTERNS": "Terraform error messages",
    "tfwrapper.load_json_source.tfdata": "state record",
    "tfwrapper._run_terraform_init.init_cmd": "command line",
    "tfwrapper._run_terraform_plan.plan_cmd": "command line",
}

CLOUD_TYPE = re.compile(r"^(tv_)?(aws|azurerm|azuread|azure|google|gcp)_")


# --------------------------------------------------------------------------
# Reading source
# --------------------------------------------------------------------------


class Literal(NamedTuple):
    module: str
    scope: str
    name: str
    node: ast.expr
    line: int

    @property
    def label(self) -> str:
        base = ".".join(p for p in (self.module, self.scope) if p)
        return f"{base}.{self.name}" if self.name else f"{base}[{first_string(self.node)}]"


def strings(node: ast.AST) -> List[str]:
    return [
        n.value
        for n in ast.walk(node)
        if isinstance(n, ast.Constant) and isinstance(n.value, str)
    ]


def first_string(node: ast.AST) -> str:
    """The first string in reading order (ast.walk is breadth first)."""
    found = [
        n
        for n in ast.walk(node)
        if isinstance(n, ast.Constant) and isinstance(n.value, str)
    ]
    return min(found, key=lambda n: (n.lineno, n.col_offset)).value if found else ""


def literals(module: str, tree: ast.Module) -> Iterator[Literal]:
    """Every outermost collection literal, with the function it is in."""

    def visit(node: ast.AST, scope: Tuple[str, ...], name: str) -> Iterator[Literal]:
        for child in ast.iter_child_nodes(node):
            if isinstance(child, (ast.List, ast.Tuple, ast.Set, ast.Dict)):
                if isinstance(getattr(child, "ctx", None), ast.Store):
                    continue
                yield Literal(module, ".".join(scope), name, child, child.lineno)
                continue
            inner, target = scope, ""
            if isinstance(child, (ast.FunctionDef, ast.ClassDef)):
                inner = scope + (child.name,)
            elif isinstance(child, (ast.Assign, ast.AnnAssign)):
                first = child.targets[0] if isinstance(child, ast.Assign) else child.target
                target = first.id if isinstance(first, ast.Name) else ""
            elif name and isinstance(child, ast.Call) and is_wrapper(child):
                target = name
            yield from visit(child, inner, target)

    yield from visit(tree, (), "")


def is_wrapper(call: ast.Call) -> bool:
    return isinstance(call.func, ast.Name) and call.func.id in ("set", "frozenset", "tuple")


class Source:
    """The reference's modules, imported or as syntax trees."""

    def __init__(self, reference: Path):
        self.reference = reference
        self.trees: Dict[str, ast.Module] = {}
        self.found: Dict[str, List[Literal]] = {}
        self.lines: Dict[str, str] = {}

    def path(self, module: str) -> str:
        return f"modules/{module}.py"

    def tree(self, module: str) -> ast.Module:
        if module not in self.trees:
            text = (self.reference / self.path(module)).read_text()
            self.trees[module] = ast.parse(text)
        return self.trees[module]

    def literals(self, module: str) -> List[Literal]:
        if module not in self.found:
            self.found[module] = list(literals(module, self.tree(module)))
        return self.found[module]

    def module(self, name: str) -> types.ModuleType:
        module = importlib.import_module(f"modules.{name}")
        if not Path(module.__file__).resolve().is_relative_to(self.reference.resolve()):
            raise SystemExit(f"imported the wrong {name}: {module.__file__}")
        return module

    def read(self, table: Table) -> Any:
        """The table's value; records its place in ``self.lines``."""
        if table.kind in ("attr", "static"):
            line, node = self._assignment(table)
            self.lines[table.key] = f"{self.path(table.module)}:{line}"
            if table.kind == "static":
                return ast.literal_eval(node)
            return getattr(self.module(table.module), table.name)
        if table.kind == "local":
            matches = [
                l
                for l in self.literals(table.module)
                if (l.scope, l.name) == (table.function, table.name)
            ]
        else:
            matches = [
                l
                for l in self.literals(table.module)
                if l.scope == table.function
                and not l.name
                and first_string(l.node) == table.first
                and self._constant(l.node)
            ]
        if len(matches) != 1:
            raise SystemExit(f"{table.key}: expected one literal, found {len(matches)}")
        self.lines[table.key] = f"{self.path(table.module)}:{matches[0].line}"
        return ast.literal_eval(matches[0].node)

    @staticmethod
    def _constant(node: ast.expr) -> bool:
        try:
            ast.literal_eval(node)
        except ValueError:
            return False
        return True

    def _assignment(self, table: Table) -> Tuple[int, ast.expr]:
        for stmt in self.tree(table.module).body:
            if isinstance(stmt, ast.Assign):
                target, value = stmt.targets[0], stmt.value
            elif isinstance(stmt, ast.AnnAssign) and stmt.value is not None:
                target, value = stmt.target, stmt.value
            else:
                continue
            if isinstance(target, ast.Name) and target.id == table.name:
                return stmt.lineno, value
        raise SystemExit(f"{table.key}: no such module-level assignment")


def check_nothing_missed(source: Source) -> List[str]:
    """Stop if a collection literal is neither dumped nor ignored.

    Looked at: collections of two strings or more that are assigned to a name,
    and unnamed ones that mention a cloud resource type.
    """
    wanted = set()
    for table in TABLES + DRAWIO_TABLES:
        if table.kind == "inline":
            wanted.add(".".join((table.module, table.function)) + f"[{table.first}]")
        else:
            wanted.add(table.key)
    unknown, used = [], set()
    for path in sorted((source.reference / "modules").glob("*.py")):
        module = path.stem
        if module in UNSCANNED:
            continue
        for literal in source.literals(module):
            texts = strings(literal.node)
            if len(texts) < 2:
                continue
            if not literal.name and not any(CLOUD_TYPE.match(t) for t in texts):
                continue
            if literal.label in wanted:
                continue
            if literal.label in IGNORED:
                used.add(literal.label)
                continue
            unknown.append(f"{source.path(module)}:{literal.line} {literal.label}")
    if unknown:
        raise SystemExit("neither dumped nor in IGNORED:\n  " + "\n  ".join(unknown))
    unused = sorted(set(IGNORED) - used)
    if unused:
        raise SystemExit(f"IGNORED entries that match nothing: {unused}")
    return sorted(used)


# --------------------------------------------------------------------------
# Provider files
# --------------------------------------------------------------------------


def public_values(module: types.ModuleType) -> Dict[str, Any]:
    """The module's own constants: no dunders, modules, functions, classes."""
    return {
        name: value
        for name, value in vars(module).items()
        if not name.startswith("_")
        and not isinstance(value, (types.ModuleType, types.FunctionType, type))
    }


def dump_rules(source: Source, provider: str) -> Dict[str, Any]:
    config = source.module(f"config.cloud_config_{provider}")
    handlers = source.module(f"config.resource_handler_configs_{provider}")
    prefix = provider.upper() + "_"

    constants = public_values(config)
    configs = constants.pop(HANDLER_CONSTANT)
    derived = constants.pop(prefix + DERIVED_CONSTANT)
    if configs is not handlers.RESOURCE_HANDLER_CONFIGS:
        raise SystemExit(f"{provider}: two different {HANDLER_CONSTANT}")
    for name, value in public_values(handlers).items():
        if name != HANDLER_CONSTANT and constants.get(name) is not value:
            raise SystemExit(f"{provider}: handler constant {name} is not dumped")

    ordered = {}
    for pattern, entry in configs.items():
        if set(entry) - set(HANDLER_KEYS):
            raise SystemExit(f"{provider}: {pattern} has unknown keys {list(entry)}")
        ordered[pattern] = {key: entry[key] for key in HANDLER_KEYS if key in entry}

    module = source.module(f"resource_handlers_{provider}")
    functions = [
        (function.__code__.co_firstlineno, name)
        for name, function in vars(module).items()
        if isinstance(function, types.FunctionType)
        and function.__module__ == module.__name__
        and not name.startswith("_")
    ]
    return {
        "name": provider,
        "constants": {name: constants[name] for name in sorted(constants)},
        "handlers": ordered,
        "handler_functions": [name for _, name in sorted(functions)],
        "derived": {DERIVED_CONSTANT: derived},
    }


def dump_icons(source: Source, provider: str) -> Dict[str, Any]:
    package = f"resource_classes.{provider}"
    text = (source.reference / "resource_classes" / provider / "terraform_icons.yml").read_text()
    mapping = yaml.safe_load(text)
    keys = re.findall(r"^([A-Za-z_]\w*):", text, re.M)
    if keys != list(mapping):
        raise SystemExit(f"{provider}: duplicate or unreadable keys in terraform_icons.yml")

    groups = importlib.import_module(f"{package}.groups")
    icons = importlib.import_module(f"{package}.icons")
    base = importlib.import_module("resource_classes")
    # An icon is under the provider's own folder, or else under resource_images/
    shared = {}
    for name, icon in mapping.items():
        cls = getattr(icons, name)
        drawn = f"{cls._icon_dir}/{cls._icon}"
        if drawn == f"resource_images/{icon}.png":
            shared[name] = drawn
        elif drawn != f"resource_images/{provider}/{icon}.png":
            raise SystemExit(f"{provider}: {name} maps to {icon} but draws {drawn}")
        if not (source.reference / drawn).is_file():
            raise SystemExit(f"{provider}: {name} draws {drawn}, which does not exist")

    classes, aliases = [], {}
    for name, value in vars(groups).items():
        if not (isinstance(value, type) and issubclass(value, base.Cluster)):
            continue
        if value is base.Cluster:
            continue
        if name == value.__name__:
            classes.append(value)
        else:
            aliases[name] = value.__name__
    # drawing.py loads the submodules in name order, so an icon would win
    both = sorted(set(aliases) & set(mapping))
    if both:
        raise SystemExit(f"{provider}: types with an icon and a container class: {both}")

    tree = ast.parse(Path(groups.__file__).read_text())
    out = {
        "icons": mapping,
        "container_classes": {
            cls.__name__: container(cls, base, tree, source.reference) for cls in classes
        },
        "container_types": aliases,
        "derived": {"shared_icon_files": shared},
    }
    shapes = source.module("config.drawio_icon_shapes")
    out["drawio_icon_shapes"] = getattr(shapes, f"DRAWIO_ICON_SHAPES_{provider.upper()}")
    if (source.reference / f"modules/config/drawio_shape_map_{provider}.py").exists():
        shape_map = source.module(f"config.drawio_shape_map_{provider}")
        out["drawio_shape_map"] = getattr(shape_map, f"DRAWIO_SHAPE_MAP_{provider.upper()}")
    return out


# --------------------------------------------------------------------------
# Container classes
# --------------------------------------------------------------------------

LABEL = "{label}"
FOOTER = {
    "label_text": "text",
    "label_icon": "icon",
    "label_icon_width": "icon_width",
    "label_icon_height": "icon_height",
    "label_position": "position",
    "label_icon_first": "icon_first",
}
BASE_ATTRIBUTES = {"label", "name", "dot", "_diagram", "_parent"}


def container(cls: type, base: types.ModuleType, tree: ast.Module, reference: Path) -> Dict[str, Any]:
    """What the class draws, found by making one."""
    signature = inspect.signature(cls.__init__)
    default = signature.parameters["label"].default
    unknown = set(signature.parameters) - {"self", "label", "badge_label", "kwargs"}
    methods = {
        n for n, v in vars(cls).items() if isinstance(v, types.FunctionType)
    } - {"__init__", "placed_in"}
    if unknown or methods or cls.__mro__[1] is not base.Cluster:
        raise SystemExit(f"{cls.__name__}: unexpected {unknown or methods or cls.__mro__}")

    out: Dict[str, Any] = {
        "default_label": None if default is inspect.Parameter.empty else default,
        "accepts_badge": "badge_label" in signature.parameters,
    }
    plain, instance = draw(cls, base, LABEL, reference)
    out.update(plain)

    variants = []
    for word in label_tests(cls, tree):
        # The class looks for the word in the label it is given
        text = f"{word} {LABEL}"
        variant, _ = draw(cls, base, text, reference)
        variant["label"] = variant["label"].replace(text, LABEL)
        if variant == plain:
            raise SystemExit(f"{cls.__name__}: {word!r} in the label changes nothing")
        variants.append({"label_contains": word, **variant})
    if variants:
        out["variants"] = variants

    if hasattr(cls, "placed_in"):
        placed = {}
        for name, on_cloud in (("on_cloud_frame", True), ("in_other_box", False)):
            before = dict(instance.dot.graph_attr)
            instance.placed_in(on_cloud)
            after = dict(instance.dot.graph_attr)
            probe = {"fontcolor": after["fontcolor"]}
            if {k: v for k, v in after.items() if before.get(k) != v}.keys() - probe.keys():
                raise SystemExit(f"{cls.__name__}.placed_in sets more than fontcolor")
            placed[name] = probe
        out["placed_in"] = placed
    return out


def draw(
    cls: type, base: types.ModuleType, label: str, reference: Path
) -> Tuple[Dict[str, Any], Any]:
    base.setdiagram(object())  # clusters insist on a diagram, but do not use it
    original, calls = base.Cluster.__init__, []

    def recording(self, label="cluster", direction="LR", graph_attr={}):
        calls.append((label, direction, dict(graph_attr)))
        original(self, label, direction, graph_attr)

    base.Cluster.__init__ = recording
    try:
        instance = cls(label=label)
    finally:
        base.Cluster.__init__ = original
    [(html, direction, attrs)] = calls

    effective = {
        **base.Cluster._default_graph_attrs,
        "label": html,
        "rankdir": direction,
        **attrs,
    }
    if dict(instance.dot.graph_attr) != effective:
        raise SystemExit(f"{cls.__name__}: attributes are not what it passed on")

    out = {
        "direction": direction,
        "label": relative(html, reference),
        "attrs": attrs,
    }
    extra = {k: v for k, v in vars(instance).items() if k not in BASE_ATTRIBUTES}
    if extra.keys() - FOOTER.keys():
        raise SystemExit(f"{cls.__name__}: unknown {extra.keys() - FOOTER.keys()}")
    if extra:
        out["corner_label"] = {
            name: relative(extra[key], reference)
            for key, name in FOOTER.items()
            if key in extra
        }
    return out, instance


def relative(value: Any, reference: Path) -> Any:
    """Image paths from the reference's root, wherever it is checked out."""
    if not isinstance(value, str):
        return value
    value = value.replace(f"{reference.resolve()}/", "").replace(f"{reference}/", "")
    if str(ROOT) in value:
        raise SystemExit(f"a local path is left in {value!r}")
    return value


def label_tests(cls: type, tree: ast.Module) -> List[str]:
    """Words w for which the class's source tests ``w in label``."""
    # A name defined twice keeps its last definition
    node = [n for n in tree.body if isinstance(n, ast.ClassDef) and n.name == cls.__name__][-1]
    return [
        n.left.value
        for n in ast.walk(node)
        if isinstance(n, ast.Compare)
        and isinstance(n.ops[0], ast.In)
        and isinstance(n.left, ast.Constant)
        and getattr(n.comparators[0], "id", "") == "label"
    ]


# --------------------------------------------------------------------------
# Common file
# --------------------------------------------------------------------------


def dump_transformers(source: Source) -> Dict[str, Any]:
    """Name -> parameters, from the signatures. ``tfdata`` is left out."""
    module = source.module("resource_transformers")
    found = []
    for name, function in vars(module).items():
        if (
            not isinstance(function, types.FunctionType)
            or function.__module__ != module.__name__
            or name.startswith("_")
            or name == "apply_transformation_pipeline"
        ):
            continue
        parameters = list(inspect.signature(function).parameters.values())
        if parameters[0].name != "tfdata":
            raise SystemExit(f"{name} does not take tfdata")
        spec = {}
        for p in parameters[1:]:
            if p.kind is not inspect.Parameter.POSITIONAL_OR_KEYWORD:
                raise SystemExit(f"{name}: {p.name} is {p.kind}")
            required = p.default is inspect.Parameter.empty
            spec[p.name] = {"type": type_name(p.annotation), "required": required}
            if not required:
                spec[p.name]["default"] = p.default
        found.append((function.__code__.co_firstlineno, name, spec))
    return {name: spec for _, name, spec in sorted(found, key=lambda f: f[0])}


def type_name(annotation: Any) -> str:
    if isinstance(annotation, type) and not getattr(annotation, "__args__", None):
        return annotation.__name__
    return str(annotation).replace("typing.", "")


def dump_common(source: Source) -> Dict[str, Any]:
    base = importlib.import_module("resource_classes")
    tables = {table.key: source.read(table) for table in TABLES}

    agentcore = source.module("agentcore_project")
    tables[AGENTCORE_TYPES_KEY] = {
        name: value
        for name, value in public_values(agentcore).items()
        if isinstance(value, str)
    }
    source.lines[AGENTCORE_TYPES_KEY] = source.path("agentcore_project")

    drawio = {table.key: source.read(table) for table in DRAWIO_TABLES}
    for name in ("drawio_aws4_shapes", "drawio_library", "drawio_resicon_colors"):
        for constant, value in public_values(source.module(f"config.{name}")).items():
            drawio[f"{name}.{constant}"] = value
            source.lines[f"{name}.{constant}"] = f"modules/config/{name}.py"

    return {
        "rules": {
            "renamed_types": source.module("config.renamed_types").RENAMED_TYPES,
            "transformers": dump_transformers(source),
            "tables": {key: tables[key] for key in sorted(tables)},
        },
        "icons": {
            "canvas_graph": base.Canvas._default_graph_attrs,
            "canvas_node": base.Canvas._default_node_attrs,
            "canvas_edge": base.Canvas._default_edge_attrs,
            "cluster_graph": base.Cluster._default_graph_attrs,
            "edge": base.Edge._default_edge_attrs,
            "drawio": {key: drawio[key] for key in sorted(drawio)},
        },
    }


# --------------------------------------------------------------------------


def dump(reference: Path) -> Dict[str, str]:
    """File name -> text."""
    sys.dont_write_bytecode = True
    sys.path.insert(0, str(reference))
    source = Source(reference)
    ignored = check_nothing_missed(source)

    documents: Dict[str, Any] = {}
    counts: Dict[str, Any] = {}
    for provider in PROVIDERS:
        rules = dump_rules(source, provider)
        icons = dump_icons(source, provider)
        documents[f"{provider}.json"] = {"rules": rules, "icons": icons}
        counts[provider] = {
            # As the module has them, with the two that have their own section
            "constants": len(rules["constants"]) + 2,
            "handlers": len(rules["handlers"]),
            "handler_functions": len(rules["handler_functions"]),
            "icons": len(icons["icons"]),
            "container_classes": len(icons["container_classes"]),
            "container_types": len(icons["container_types"]),
        }
    common = dump_common(source)
    documents["common.json"] = common
    counts["common"] = {
        "renamed_types": len(common["rules"]["renamed_types"]),
        "transformers": len(common["rules"]["transformers"]),
        "tables": len(common["rules"]["tables"]),
        "drawio_tables": len(common["icons"]["drawio"]),
    }

    files = {name: dumps(encode(document)) for name, document in documents.items()}
    described = describe_reference(reference)
    files["manifest.json"] = dumps(
        {
            "format": FORMAT,
            "generator": "tools/oracle/dumpconfig.py",
            "reference": {k: described[k] for k in ("version", "commit", "dirty")},
            "python": platform.python_version(),
            "counts": counts,
            "sha256": {name: sha256(text) for name, text in files.items()},
            "sources": dict(sorted(source.lines.items())),
            "not_dumped": {
                "modules": UNSCANNED,
                "literals": {label: IGNORED[label] for label in ignored},
            },
        }
    )
    return files


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--reference", type=Path, default=DEFAULT_REFERENCE)
    parser.add_argument("-o", "--out", type=Path, default=DEFAULT_OUT)
    parser.add_argument("--check", action="store_true", help="compare with --out; write nothing")
    args = parser.parse_args(argv)

    files = dump(args.reference.resolve())
    if args.check:
        stale = [
            name
            for name, text in files.items()
            if not (args.out / name).is_file()
            or (args.out / name).read_bytes() != text.encode()
        ]
        for name in stale:
            print(f"stale: {args.out / name}", file=sys.stderr)
        return 1 if stale else 0
    args.out.mkdir(parents=True, exist_ok=True)
    for name, text in files.items():
        (args.out / name).write_bytes(text.encode())
        print(f"{name}: {len(text)} bytes")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
