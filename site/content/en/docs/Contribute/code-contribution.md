---
title: "Code Contribution"
linkTitle: "Code"
weight: 900
description: >
  How to contribute code to the Agones projects
---

Agones is made up of several repositories, and each has its own guide to building, testing and submitting changes.

| Repository | What it is | How to contribute |
|---|---|---|
| [agones](https://github.com/agones-dev/agones) | Agones itself: controllers, SDKs, Helm chart, examples and this website | [Contributing guide](https://github.com/agones-dev/agones/blob/main/CONTRIBUTING.md) and [developer guide](https://github.com/agones-dev/agones/blob/main/build/README.md) |
| [headlamp-plugin](https://github.com/agones-dev/headlamp-plugin) | Agones plugin for the [Headlamp](https://headlamp.dev) Kubernetes UI | [Contributing guide](https://github.com/agones-dev/headlamp-plugin/blob/main/CONTRIBUTING.md) |
| [community](https://github.com/agones-dev/community) | Feature proposals, and how the project is run | [README](https://github.com/agones-dev/community/blob/main/README.md#contributing) |

## Finding something to work on

If you're new to Agones, look for issues with these labels:

- [good first issue](https://github.com/agones-dev/agones/labels/good%20first%20issue): smaller, and easier to get
  started with.
- [help wanted](https://github.com/agones-dev/agones/labels/help%20wanted): ready for anyone to pick up, and sometimes
  more complex.

For anything large, open an issue to discuss the design before you write code. Big features may need an
[Agones Feature Proposal]({{< relref "./_index.md#agones-feature-proposals" >}}).

## Before you open a pull request

Every repository asks that you:

- sign off your commits for the [Developer Certificate of Origin](https://developercertificate.org/), with
  `git commit -s`.
- follow the [AI usage policy](https://github.com/agones-dev/agones/blob/main/CONTRIBUTING.md#ai-usage-policy),
  including disclosing any use of AI tools in your pull request's description.
- follow the [Code of Conduct](https://github.com/agones-dev/agones/blob/main/code-of-conduct.md).
