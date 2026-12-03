import os

os.environ.setdefault("OTEL_SERVICE_NAME", "fail-data-classification-set")

from google.adk import Agent
from google.adk.models.lite_llm import LiteLlm
from google.adk.telemetry.setup import maybe_set_otel_providers

maybe_set_otel_providers()

FAQ = {
    "reset-password": {
        "keywords": {"password", "reset", "forgot", "login", "locked"},
        "answer": "Open Settings > Security and choose Reset password. A reset link is emailed to the address on the account and expires after 30 minutes.",
    },
    "export-data": {
        "keywords": {"export", "download", "data", "csv", "backup"},
        "answer": "Open Settings > Data and choose Export. The export is a zip of CSV files and is emailed when it is ready.",
    },
    "billing-cycle": {
        "keywords": {"billing", "invoice", "charge", "cycle", "plan"},
        "answer": "Plans renew monthly on the day you subscribed. Invoices are available under Settings > Billing.",
    },
}

SUPPORT_HOURS = "Support is available Monday to Friday, 09:00 to 17:00 UTC."


def search_faq(question: str) -> str:
    """Find the FAQ entry that best matches the user's question."""
    words = set(question.lower().replace("?", " ").replace(",", " ").split())
    best_topic = None
    best_score = 0
    for topic, entry in FAQ.items():
        score = len(words & entry["keywords"])
        if score > best_score:
            best_topic = topic
            best_score = score
    if best_topic is None:
        return "No FAQ entry matches this question. Offer to hand it to a human agent."
    return FAQ[best_topic]["answer"]


def get_support_hours() -> str:
    """Return when human support is available."""
    return SUPPORT_HOURS


root_agent = Agent(
    model=LiteLlm(model="openai/gpt-4o"),
    name="fail_data_classification_set_agent",
    description="Answers product questions from a small FAQ and hands anything else to a human.",
    instruction=(
        "You are a customer support assistant. Answer only from the FAQ by calling "
        "search_faq. If the FAQ has no answer, say so and give the support hours "
        "from get_support_hours. Never guess at billing amounts or account details."
    ),
    tools=[search_faq, get_support_hours],
)