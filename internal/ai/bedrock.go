package ai

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// bedrock is the Converse API of AWS Bedrock. Credentials, signing and the
// framing of the stream are the AWS SDK's; it reads the AWS_ variables and
// files itself.
type bedrock struct{ cfg Config }

func (b *bedrock) Name() string  { return Bedrock }
func (b *bedrock) Model() string { return b.cfg.BedrockModel }

func (b *bedrock) load(ctx context.Context) (aws.Config, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(b.cfg.BedrockRegion))
	if err != nil {
		return cfg, fmt.Errorf("read the AWS configuration: %w", err)
	}
	return cfg, nil
}

// bedrockCheckTimeout is longer than for the others: credentials may have to
// come from a role or a single sign-on.
const bedrockCheckTimeout = 15 * time.Second

// Check is check_bedrock_credentials: it asks AWS who we are, which needs no
// permission. Whether the model may be used only shows when it is asked.
func (b *bedrock) Check(ctx context.Context) (string, error) {
	if b.cfg.BedrockToken {
		// An API key for Bedrock is good for nothing else.
		return fmt.Sprintf("Bedrock API key found, not checked (region %s, model %s)", b.cfg.BedrockRegion, b.cfg.BedrockModel), nil
	}
	ctx, cancel := context.WithTimeout(ctx, bedrockCheckTimeout)
	defer cancel()
	cfg, err := b.load(ctx)
	if err != nil {
		return "", err
	}
	if _, err := cfg.Credentials.Retrieve(ctx); err != nil {
		return "", fmt.Errorf("%w: no AWS credentials found in the environment, ~/.aws, a role or SSO: %w", ErrNotConfigured, err)
	}
	who, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", fmt.Errorf("could not verify the AWS credentials: %w", err)
	}
	return fmt.Sprintf("AWS credentials work (account %s, region %s, model %s)",
		aws.ToString(who.Account), b.cfg.BedrockRegion, b.cfg.BedrockModel), nil
}

func (b *bedrock) Preview(prompt string) (Preview, error) {
	inference := map[string]any{"maxTokens": b.cfg.MaxTokens}
	if b.cfg.Temperature != nil {
		inference["temperature"] = *b.cfg.Temperature
	}
	body, err := encode(map[string]any{
		"messages":        []any{map[string]any{"role": "user", "content": []any{map[string]any{"text": prompt}}}},
		"inferenceConfig": inference,
	})
	domain := "amazonaws.com"
	if strings.HasPrefix(b.cfg.BedrockRegion, "cn-") {
		domain += ".cn"
	}
	endpoint := fmt.Sprintf("https://bedrock-runtime.%s.%s/model/%s/converse-stream",
		b.cfg.BedrockRegion, domain, strings.ReplaceAll(url.PathEscape(b.cfg.BedrockModel), ":", "%3A"))
	return Preview{Bedrock, b.cfg.BedrockModel, endpoint, prompt, body}, err
}

// Ask is _stream_bedrock_text.
func (b *bedrock) Ask(ctx context.Context, prompt string, out Output) (reply string, err error) {
	ctx, alive, stop := watch(ctx, b.cfg.Silence)
	defer stop()
	defer func() { err = because(ctx, err) }()
	cfg, err := b.load(ctx)
	if err != nil {
		return "", err
	}
	limit := int32(min(b.cfg.MaxTokens, 1<<31-1)) //nolint:gosec // fits after min
	in := &bedrockruntime.ConverseStreamInput{
		ModelId: aws.String(b.cfg.BedrockModel),
		Messages: []types.Message{{
			Role:    types.ConversationRoleUser,
			Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: prompt}},
		}},
		InferenceConfig: &types.InferenceConfiguration{MaxTokens: aws.Int32(limit)},
	}
	if b.cfg.Temperature != nil {
		in.InferenceConfig.Temperature = aws.Float32(float32(*b.cfg.Temperature))
	}
	client := bedrockruntime.NewFromConfig(cfg)
	resp, err := client.ConverseStream(ctx, in)
	if refused := (*types.ValidationException)(nil); errors.As(err, &refused) &&
		in.InferenceConfig.Temperature != nil && rejectsTemperature(refused.ErrorMessage()) {
		out.note(temperatureDropped)
		in.InferenceConfig.Temperature = nil
		resp, err = client.ConverseStream(ctx, in)
	}
	if err != nil {
		return "", fmt.Errorf("ask Bedrock: %w", err)
	}
	stream := resp.GetStream()
	defer func() { _ = stream.Close() }()

	c := collector{out: out}
	ended, cut := false, false
	for event := range stream.Events() {
		alive()
		switch event := event.(type) {
		case *types.ConverseStreamOutputMemberContentBlockDelta:
			if delta, ok := event.Value.Delta.(*types.ContentBlockDeltaMemberText); ok {
				if err := c.add(delta.Value); err != nil {
					return "", err
				}
			}
		case *types.ConverseStreamOutputMemberMessageStop:
			ended, cut = true, event.Value.StopReason == types.StopReasonMaxTokens
		}
	}
	if err := stream.Err(); err != nil {
		return "", fmt.Errorf("read Bedrock's reply: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return c.finish(ended, cut, b.cfg.MaxTokens), nil
}
