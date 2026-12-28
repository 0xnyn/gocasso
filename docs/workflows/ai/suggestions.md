---
title: "AI suggestions"
description: "Ask a language model for a title, arrow labels and flows, and see first what would be sent."
---

Use this when the diagram from your code is right and needs words. A language model can suggest a title, labels for arrows, the people and networks outside the cloud, and numbered flows. This is off unless you pass `--ai-annotate`.

You need a diagram and one of three services: Ollama (on your machine), AWS Bedrock, or a server with OpenAI's chat completions API.

[//]: # (skip: it asks a model)

```sh
gocasso draw --source . --ai-annotate ollama
gocasso draw --source . --ai-annotate restapi --ai-preview   # show what would be sent; send nothing
```

The suggestions are saved as `gocasso.ai.yml` in the current folder and used again by later runs without a model.

The backends are `bedrock`, `ollama` and `restapi`: see [backends and settings](#backends-and-settings). `draw`, `html` and `graph` take `--ai-annotate`. These flags go with it:

| Flag | Does |
|---|---|
| `--ai-annotate <service>` | Asks a model through `bedrock`, `ollama` or `restapi` |
| `--ai-preview` | Prints what would be sent, sends nothing and draws nothing |
| `--ai-strict` | Fails if the model gives no suggestions |
| `--ollama-host <address>` | The Ollama server; only with `--ai-annotate ollama` |
| `--ollama-model <model>` | The model in Ollama; only with `--ai-annotate ollama` |

## Look before you send

`--ai-preview` needs no network and no model. In a folder of its own, with a small graph file:

[//]: # (folder: empty)

[//]: # (file: app.tvg.json)

```json
{ "aws_lambda_function.api": ["aws_dynamodb_table.orders"] }
```

```sh
gocasso draw --source app.tvg.json --ai-annotate ollama --ai-preview
```

[//]: # (output)

```text
Backend:  ollama
Model:    llama3
Endpoint: http://localhost:11434/api/chat
...
aws_dynamodb_table.orders
aws_lambda_function.api
...
aws_lambda_function.api -> aws_dynamodb_table.orders
...
```

The `restapi` backend needs its three settings also for a preview:

```sh
export GOCASSO_RESTAPI_URL=https://api.openai.com/v1/chat/completions
export GOCASSO_RESTAPI_KEY=not-a-real-key
export GOCASSO_RESTAPI_MODEL=your-model
gocasso draw --source app.tvg.json --ai-annotate restapi --ai-preview
```

[//]: # (output)

```text
Backend:  restapi
Model:    your-model
Endpoint: https://api.openai.com/v1/chat/completions
...
```

## Set up a backend

<Tabs>
<Tab title="Ollama">

Run [Ollama](https://ollama.com) and fetch a model, then name it:

[//]: # (skip: it asks a model)

```sh
ollama pull llama3
gocasso draw --source . --ai-annotate ollama --ollama-model llama3
```

</Tab>
<Tab title="OpenAI-compatible">

Set the full address of the chat completions endpoint, a key and a model:

[//]: # (skip: it asks a hosted model)

```sh
export GOCASSO_RESTAPI_URL=https://api.openai.com/v1/chat/completions
export GOCASSO_RESTAPI_KEY=your-key
export GOCASSO_RESTAPI_MODEL=your-model
gocasso draw --source . --ai-annotate restapi
```

</Tab>
<Tab title="AWS Bedrock">

Your AWS credentials must allow the model in the region:

[//]: # (skip: it asks a hosted model)

```sh
export GOCASSO_BEDROCK_REGION=eu-west-1
export GOCASSO_BEDROCK_MODEL_ID=your-model-or-inference-profile
gocasso draw --source . --ai-annotate bedrock
```

</Tab>
</Tabs>

The default model ID is a `us.` inference profile; in another region, set one that works there. These backends have been tested against stand-in servers, not yet against the real services, so read the preview and the warnings on your first run.

## What leaves your machine

With `--ai-annotate`, one prompt is sent to the backend you choose: the names of the resources and links, and with Terraform code parts of the README, comments and tags, with secrets removed as far as they can be recognised. [What is sent and what is not](./privacy.md) has the details.

## What a suggestion can do

| It can | It cannot |
|---|---|
| Set the title | Remove or disconnect anything |
| Label an arrow that exists | Add an arrow between your resources |
| Add an actor from a short list, such as `tv_aws_users.users`, with arrows from it to your resources | Add any other node |
| Add flows over nodes and arrows that exist | Change an attribute |

Whatever else the model writes is left out, with a warning for each item. Your own annotations win: a title, a flow of the same name or a label that you wrote stays.

The same check runs each time a saved file is used, so a label for a resource that is gone is left out.

Suggestions can still be wrong. A model may misunderstand what an arrow is for; read the labels before you publish the diagram.

A reply that labels an arrow that exists and one that does not looks like this on the terminal:

```text
Asking restapi (local-model) for suggestions..
AI suggestions: a title, 1 arrow label. Saved in /path/to/gocasso.ai.yml
Warning: AI connect: aws_sqs_queue.orders -> aws_s3_bucket.nope: aws_s3_bucket.nope is not in the diagram
Wrote architecture-aws.png
```

## With your annotation file

Saved suggestions and your own [annotations](../../guide/shape/annotations.md) are joined: yours, in `terravision.yml`, `gocasso.yml` or the file of `--annotate`, win where both set the same thing. Put your text in your own file, as `gocasso.ai.yml` is written anew by each run.

## Backends and settings

Each variable also works with the prefix `TV_`; `GOCASSO_` wins if both are set.

| Variable | For | Default |
|---|---|---|
| `GOCASSO_OLLAMA_HOST`, or `--ollama-host` | `ollama` | `OLLAMA_HOST`, or else `http://localhost:11434` |
| `GOCASSO_OLLAMA_MODEL`, or `--ollama-model` | `ollama` | `llama3` |
| `GOCASSO_OLLAMA_NUM_CTX` | `ollama` | The server's |
| `GOCASSO_RESTAPI_URL` | `restapi` | Required: the full address, such as `https://api.openai.com/v1/chat/completions` |
| `GOCASSO_RESTAPI_KEY` | `restapi` | Required; any text if the server needs none |
| `GOCASSO_RESTAPI_MODEL` | `restapi` | Required |
| `GOCASSO_BEDROCK_REGION` | `bedrock` | `us-east-1` |
| `GOCASSO_BEDROCK_MODEL_ID` | `bedrock` | `us.anthropic.claude-haiku-4-5-20251001-v1:0` |
| `GOCASSO_AI_TEMPERATURE` | all | `0`. Empty or `none` leaves it out |
| `GOCASSO_AI_MAX_TOKENS` | all | `10000` |
| `GOCASSO_AI_TIMEOUT` | all | `5m`, for Ollama `15m`: how long the backend may send nothing |

Bedrock uses your usual AWS credentials: variables, `~/.aws`, a role or single sign-on.

Ollama cuts a prompt that does not fit its context window, without saying so. For a large diagram, set `GOCASSO_OLLAMA_NUM_CTX` to about a third of the size that `--ai-preview` reports, plus the maximum number of tokens in the reply. A larger window needs more memory.

## When it fails

The diagram is drawn without new suggestions, with a warning, if the backend cannot be reached, refuses, stops answering, or replies with something that is no annotation file. Suggestions from an earlier run are then used, if there are any. With `--ai-strict` the command fails instead.

For example, with no Ollama at that address:

[//]: # (exit: 1)

```sh
gocasso draw --source app.tvg.json --ai-annotate ollama --ollama-host 127.0.0.1:9 --ai-strict
```

[//]: # (output)

```text
Error: AI backend ollama: cannot reach http://127.0.0.1:9/api/tags: dial tcp 127.0.0.1:9: connect: connection refused
```

## The saved file

`gocasso.ai.yml` is an annotation file of format 0.2 with a `generated_by` block that names the backend, the model and the time. It is looked for in the folder of the code and in the current one, by exactly this name. A `terravision.ai.yml` is read if there is no `gocasso.ai.yml` next to it; the two are not joined. Each `--ai-annotate` run that succeeds replaces the file, so put your own annotations in another one. Commit it to get the same diagram everywhere without asking a model again.

A `tfdata.json` is drawn as it was recorded, without saved suggestions. A graph file does not pick up the saved file by itself either; name it with `--annotate gocasso.ai.yml`.

## Next

- [What is sent and what is not](./privacy.md)
- [Annotations](../../guide/shape/annotations.md)
