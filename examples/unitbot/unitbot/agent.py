import os

from google.adk import Agent
from google.adk.models.lite_llm import LiteLlm

from .mcp_tools import get_mcp_tools
from .prompts_loader import build_instruction

# Initialize OpenTelemetry
# Set service name from environment variable for OpenTelemetry
os.environ.setdefault('OTEL_SERVICE_NAME', 'unitbot')

from google.adk.telemetry.setup import maybe_set_otel_providers
maybe_set_otel_providers()


# Length units expressed in metres.
_LENGTH = {
    "mm": 0.001, "cm": 0.01, "m": 1.0, "km": 1000.0,
    "in": 0.0254, "ft": 0.3048, "yd": 0.9144, "mi": 1609.344,
}
# Weight units expressed in kilograms.
_WEIGHT = {
    "mg": 0.000001, "g": 0.001, "kg": 1.0,
    "oz": 0.028349523125, "lb": 0.45359237,
}


def convert_length(value: float, from_unit: str, to_unit: str) -> str:
    """Convert a length. Supported units: mm, cm, m, km, in, ft, yd, mi."""
    src, dst = from_unit.lower(), to_unit.lower()
    if src not in _LENGTH or dst not in _LENGTH:
        return f"Unsupported length unit. Use one of: {', '.join(_LENGTH)}."
    result = value * _LENGTH[src] / _LENGTH[dst]
    return f"{value} {src} = {result:.6g} {dst}"


def convert_weight(value: float, from_unit: str, to_unit: str) -> str:
    """Convert a weight. Supported units: mg, g, kg, oz, lb."""
    src, dst = from_unit.lower(), to_unit.lower()
    if src not in _WEIGHT or dst not in _WEIGHT:
        return f"Unsupported weight unit. Use one of: {', '.join(_WEIGHT)}."
    result = value * _WEIGHT[src] / _WEIGHT[dst]
    return f"{value} {src} = {result:.6g} {dst}"


def convert_temperature(value: float, from_unit: str, to_unit: str) -> str:
    """Convert a temperature. Supported units: c, f, k."""
    src, dst = from_unit.lower(), to_unit.lower()
    to_celsius = {"c": lambda v: v, "f": lambda v: (v - 32) * 5 / 9, "k": lambda v: v - 273.15}
    from_celsius = {"c": lambda v: v, "f": lambda v: v * 9 / 5 + 32, "k": lambda v: v + 273.15}
    if src not in to_celsius or dst not in from_celsius:
        return "Unsupported temperature unit. Use one of: c, f, k."
    result = from_celsius[dst](to_celsius[src](value))
    return f"{value} {src} = {result:.6g} {dst}"


def create_model():
    """Use an OpenAI model via LiteLLM."""
    return LiteLlm(model="openai/gpt-4o")


mcp_tools = get_mcp_tools()
root_agent = Agent(
    model=create_model(),
    name="unitbot_agent",
    description="A helpful agent that converts between units of length, weight and temperature",
    instruction=build_instruction("""
    You convert units. Always call the matching conversion tool instead of
    doing the arithmetic yourself, then state the result in one short sentence.
    If a unit is not supported, say which units are available.
    """),
    tools=[
        convert_length,
        convert_weight,
        convert_temperature,
    ] + (mcp_tools if mcp_tools else []),
)
