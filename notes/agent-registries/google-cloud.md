# Google Cloud Agent Registry

**What a team sees.** The Google Cloud console has an Agents tab where a developer can find an agent and open its details. For agents that speak Agent2Agent (A2A), the useful unit of discovery is a **skill**. A developer looking for “order status” can find a suitable agent even if they do not know its name or which team built it. The registry also catalogs MCP servers and standalone skills. [Agent Registry overview](https://docs.cloud.google.com/agent-registry/overview) · [Agent details](https://docs.cloud.google.com/agent-registry/manage-agents)

## Inside an entry

Imagine Support maintains an agent named **Fulfilment assistant**. Its card describes the skill *look up an order*. Sales can find it by that skill, inspect its version and supported interface, and decide whether to call it. The names here are illustrative. The diagram shows the relationship between the record and the running service.

```mermaid
flowchart TB
    Support["Support team"]
    Sales["Sales application"]
    subgraph Registry["Google Cloud Agent Registry"]
        Card["Stored Agent Card<br/>Fulfilment assistant<br/>Skill: order lookup · A2A endpoint"]
        Search["Catalog search"]
        Card -->|"Indexes name and skills"| Search
    end
    Agent["Running Fulfilment assistant"]
    Support -->|"Registers the card"| Card
    Sales -->|"1. Find an agent that can look up orders"| Search
    Search -->|"2. Return the matching entry and endpoint"| Sales
    Sales -->|"3. A2A request: Where is order 123?"| Agent
    Agent -->|"4. A2A reply: Order 123 has shipped"| Sales
```

## Which standards apply?

- **A2A entries.** Google validates the Agent Card, retains its JSON and extracts searchable fields. Supported card versions include 0.3 and 1.0. The agent's own release version and the A2A protocol version answer different questions. One identifies the release a team is using. The other tells a client how to interpret the interface. [Google's A2A indexing rules](https://docs.cloud.google.com/agent-registry/a2a-protocol)
- **Ordinary HTTP services.** Google also supports agent entries classified as `NO_SPEC`. A standard REST agent can be found by name and description. Searchable A2A skills require an A2A card. A team can therefore make an existing service discoverable before adopting the richer protocol. [Registration types and examples](https://docs.cloud.google.com/agent-registry/manual-registration)
- **Discovery and permission to act.** In Gemini Enterprise, viewing the registry and invoking an agent require separate permissions. A well-formed card tells a client how to communicate. The serving platform checks whether that caller may invoke the agent. [Discovery and invocation permissions](https://docs.cloud.google.com/gemini/enterprise/docs/invoke-agent-a2a)

## Where the source repository fits

A folder can hold the implementation, tests and a copy of the card. A team that wants to copy the code can stop there. A team that wants to use Support's already-running service also needs its address and a shared message format. A2A supplies that runtime contract, including messages and a task model for work that takes time. A registry makes those contracts searchable across many agents. [A2A specification](https://a2a-protocol.org/latest/specification/)

**Examples to inspect.** Google's manual registration guide includes concrete console fields and configuration examples for both A2A and REST entries. The A2A project's Python sample collection shows the other side of the interface: agents you can run as separate servers. [Google registry examples](https://docs.cloud.google.com/agent-registry/manual-registration) · [A2A sample agents on GitHub](https://github.com/a2aproject/a2a-samples/blob/main/samples/python/agents/README.md)

*Public product documentation reviewed 4 December 2026.*
