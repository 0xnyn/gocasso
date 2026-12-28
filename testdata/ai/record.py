"""Records the prompts of TerraVision for internal/ai's parity tests.

It runs llm.py's generate_ai_annotations with the call to the model replaced, so
no model is asked. Run from the repository root:

    PYTHONDONTWRITEBYTECODE=1 .tools/oracle-060/bin/python testdata/ai/record.py

Inputs are the finished states in testdata/golden and the small ones in
projects/. Outputs are prompts.json, with a hash of each prompt and the part of
it that is not in the template, and one whole prompt for each provider.
"""

import hashlib
import json
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
HERE = ROOT / "testdata" / "ai"
sys.path.insert(0, str(ROOT / "reference" / "terravision-0.60"))
import modules.llm as llm  # noqa: E402

WHOLE = {"aws/wordpress": "aws", "azure/azure-vm-vmss": "azure", "gcp/gcp-us2-igm": "gcp"}


def finished(case: Path) -> dict:
    """The state after the last step: the steps' changes over the input."""
    state = json.loads((case / "input.tfdata.json").read_text(encoding="utf-8"))
    for step in sorted((case / "steps").glob("*.json")):
        delta = json.loads(step.read_text(encoding="utf-8"))
        state.update(delta["state"])
        for key in delta.get("removed", []):
            state.pop(key, None)
    return state


def prompt_of(tfdata: dict, source_dir) -> str:
    seen = []
    llm.create_ollama_client = lambda host: None
    llm._stream_ollama_text = lambda client, prompt, model: seen.append(prompt) or ""
    with tempfile.TemporaryDirectory() as out:
        llm.generate_ai_annotations(tfdata, "ollama", source_dir, out)
    return seen[0]


def main() -> None:
    record = {}
    golden = ROOT / "testdata" / "golden"
    cases = [(str(p.parent.relative_to(golden)), finished, None) for p in sorted(golden.glob("*/*/steps"))]
    cases += [
        ("projects/" + p.name, lambda d: json.loads((d / "tfdata.json").read_text(encoding="utf-8")), p)
        for p in sorted((HERE / "projects").iterdir())
    ]
    for name, load, source in cases:
        tfdata = load(source or golden / name)
        prompt = prompt_of(tfdata, str(source) if source else None)
        record[name] = {
            "sha256": hashlib.sha256(prompt.encode()).hexdigest(),
            "characters": len(prompt),
            "context": llm._extract_context_block(tfdata, str(source) if source else None),
        }
        if name in WHOLE:
            (HERE / f"prompt-{WHOLE[name]}.txt").write_text(prompt, encoding="utf-8")
    text = json.dumps(record, ensure_ascii=False, indent=1) + "\n"
    (HERE / "prompts.json").write_text(text, encoding="utf-8")


main()
