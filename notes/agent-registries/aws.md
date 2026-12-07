# AWS Agent Registry

**What a team sees.** AWS presents a searchable record directory. An agent sits alongside other resource types, including MCP servers and skills. Someone browsing the directory can narrow results by type or version, open a record and inspect its protocol configuration as JSON. This makes the public interface of an agent visible even when its implementation lives in a different team's repository. [Directory and search](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-search-records.html) · [Record details](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-create-manage-records.html)

## Inside an entry

An illustrative record for Support's **Order tracker** might have the unique name `order-tracker`, record type `AGENT`, record version `2.1` and tag `team=support`. Those fields identify the catalog entry. A separate **descriptor** explains what the resource exposes. This example uses an A2A card.

```mermaid
flowchart TB
    Sales["Sales application"]
    subgraph Registry["AWS Agent Registry"]
        Record["Order tracker record<br/>Type: AGENT · version · tags · revision status"]
        Card["Primary descriptor in this example<br/>A2A Agent Card with skills and endpoint"]
        Directory["Search and record details"]
        Record --- Card
        Record -->|"Approved revision appears in search"| Directory
    end
    Agent["Running Order tracker at its A2A endpoint"]
    Sales -->|"1. Search for order tracking"| Directory
    Directory -->|"2. Return matching approved records"| Sales
    Sales -->|"3. Read the selected record"| Directory
    Directory -->|"4. Return details including the A2A descriptor"| Sales
    Sales -->|"5. Send authorised A2A request for order 123"| Agent
    Agent -->|"6. Return order status"| Sales
```

Search identifies the approved record. Its descriptor gives the client the interface to use. In this example Sales then contacts the advertised A2A endpoint with credentials accepted by the agent. [AWS discovery API](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-search-records.html) · [Record details](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-create-manage-records.html)

## Which standards apply?

- **Across records.** The record type classifies the resource and limits the primary descriptors AWS accepts. Each record has exactly one primary descriptor. A common metadata structure gives search clients consistent fields to filter on. Tags are an example of metadata an organisation can use for its own labels. [Record types and descriptor rules](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-supported-record-types.html)
- **Within an agent record.** AWS documents A2A, MCP server and custom primary descriptors as options for the `AGENT` type. When the descriptor is an A2A card, AWS checks the card against its declared schema. For example, A2A 1.0 describes endpoints in `supportedInterfaces`, while 0.3 uses a top-level `url`. A consumer needs the descriptor type and version to interpret the payload correctly. [Supported formats and sample JSON](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-supported-record-types.html)
- **Which revision teams discover.** Search returns the approved revision of a record. A later draft or rejected update leaves the approved revision in search. Deprecated records drop out of results. For a consuming team, this answers a practical question: which interface description does the catalog currently endorse? [Search behaviour by revision](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-search-records.html)

## Example to inspect

AWS publishes a sample application specifically for the registry. Start with the README to see the catalog use case and the AWS SAM deployment. Then compare its records with the minimal A2A example in the descriptor reference. The sample uses the dedicated `agent-registry` namespace, an important detail when comparing it with older AgentCore examples. [AWS registry demo on GitHub](https://github.com/aws-samples/sample-aws-agent-registry-demo) · [Descriptor examples](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/registry-supported-record-types.html)

**A simple analogy.** A library uses the same catalog number system for everything on its shelves. A board game's entry can also point to a rulebook. Similarly, the registry record helps a team find the resource, and an A2A descriptor tells its software how to interact with that particular kind of resource.

*Public product documentation reviewed 4 December 2026.*
