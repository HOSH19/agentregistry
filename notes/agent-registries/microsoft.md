# Microsoft 365 Agent Registry

**What an admin sees.** The Microsoft 365 admin center provides an organisation-wide agent inventory. An admin can filter the list by publisher type, platform and status. Opening an agent shows details such as its description, availability, publisher, platform and version. This layout answers governance questions directly: Who distributes this agent? Where was it built? Which shared agents need a new owner? [Registry and filters](https://learn.microsoft.com/en-us/microsoft-365/admin/manage/agent-registry) · [Agent details](https://learn.microsoft.com/en-us/microsoft-365/admin/manage/agent-details)

## Inside an entry

Imagine an internal **Order tracker** appears alongside Microsoft and partner agents. An admin can look for its publisher, inspect its availability and review its ownership. If the tracker is a Microsoft 365 Copilot **declarative agent**, its app package also contains a manifest, a machine-readable file that describes how Copilot should behave. The admin inventory and the developer's package describe the same agent for different audiences.

```mermaid
flowchart TB
    Admin["Microsoft 365 admin"]
    subgraph Registry["Microsoft 365 Agent Registry"]
        Entry["Order tracker inventory entry<br/>Publisher · platform · status · availability"]
        View["Inventory filters and agent details"]
        Entry -->|"Supplies details"| View
    end
    Admin -->|"Filter agents or open Order tracker"| View
    View -->|"Return matching entries and availability details"| Admin

    Employee["Sales employee in Microsoft 365 Copilot"]
    Runtime["Copilot runtime running the declarative Order tracker"]
    Orders["Company order API"]
    Employee -->|"1. Open available agent and ask about order 123"| Runtime
    Runtime -->|"2. Call configured order lookup action"| Orders
    Orders -->|"3. Return permitted order data"| Runtime
    Runtime -->|"4. Reply with order status"| Employee
```

The diagram shows two audiences. An admin queries the inventory to see who distributes the agent and whether it is available. An employee opens the available agent in Copilot. For this declarative-agent example, Copilot runs the instructions and calls a configured order API to answer the employee. Other agent types can use different runtimes. [Admin registry](https://learn.microsoft.com/en-us/microsoft-365/admin/manage/agent-registry) · [Declarative agent runtime](https://learn.microsoft.com/en-us/microsoft-365/copilot/extensibility/declarative-agent-architecture)

## Which standards apply?

- **Across the inventory.** Microsoft presents common administrative categories so that agents from different sources can be filtered together. Publisher type describes who distributes an agent. Platform describes where it was built. Ownership is a governance signal: admins can identify ownerless shared agents. A visible inventory field therefore should not be interpreted as a mandatory field that every developer had to supply. [Registry filters and ownerless agents](https://learn.microsoft.com/en-us/microsoft-365/admin/manage/agent-registry)
- **For Copilot declarative agents.** The v1.9 manifest requires `version`, `name`, `description` and `instructions`. Here `version` identifies the manifest schema. Capabilities and actions are optional. These rules apply to this agent type. Other agent types can share the same admin inventory. [Declarative agent schema](https://learn.microsoft.com/en-us/microsoft-365/copilot/extensibility/declarative-agent-manifest)
- **For access and safety.** Admins can manage agent availability and block an agent across the organisation. Connected services have their own permissions and credentials. For an order tracker, the audience allowed to open the agent and the orders a particular user may read are two separate checks. [Governance actions and connected-service permissions](https://learn.microsoft.com/en-us/microsoft-agent-365/admin/agent-actions)

## Examples to inspect

For the admin's view, use the registry and agent details writeups. For the builder's view, open Microsoft's sample repository and compare `appPackage/manifest.json` with `appPackage/declarativeAgent.json`. The first describes the app package. The second contains the agent definition. Consult the versioned schema when comparing the sample with the current required fields. [Admin inventory](https://learn.microsoft.com/en-us/microsoft-365/admin/manage/agent-registry) · [Microsoft sample package on GitHub](https://github.com/microsoft/learn-declarative-agent-vscode) · [Manifest reference](https://learn.microsoft.com/en-us/microsoft-365/copilot/extensibility/declarative-agent-manifest)

**A simple analogy.** The school roster helps a teacher see who is in each class. A worksheet tells one child what to do. The inventory serves the roster's purpose, while the declarative agent's instructions serve the worksheet's purpose.

*Public product documentation reviewed 4 December 2026.*
