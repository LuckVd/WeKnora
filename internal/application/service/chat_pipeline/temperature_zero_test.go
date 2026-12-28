package chatpipeline

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// A quick-answer agent configured with temperature 0 must still send
// temperature=0 on the wire instead of letting the provider apply its own
// default.
func TestPrepareChatModelSendsExplicitZeroTemperature(t *testing.T) {
	svc := &stubModelService{model: &openStreamChat{}}
	cm := &types.ChatManage{PipelineRequest: types.PipelineRequest{
		ChatModelID:       "chat-model",
		ChatModelTenantID: 1,
		TenantID:          2,
		SummaryConfig:     types.SummaryConfig{Temperature: 0},
	}}

	_, opt, err := prepareChatModel(context.Background(), svc, cm)
	require.NoError(t, err)
	require.Equal(t, 0.0, opt.Temperature)
	require.True(t, opt.TemperatureSet)

	client := openaicompletions.New(openaicompletions.Config{
		Endpoint: api.Endpoint{BaseURL: "http://provider/v1", Model: "chat-model", ModelID: "chat-model"},
		Settings: api.DefaultOpenAICompletions(),
	})
	body, err := client.BuildRequestBody([]api.Message{{Role: "user", Content: "hi"}}, opt, true)
	require.NoError(t, err)
	temperature, ok := body["temperature"]
	require.True(t, ok, "request body must carry temperature")
	require.Equal(t, 0.0, temperature)
}
