package bot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	weChatGetUpdatesPath   = "ilink/bot/getupdates"
	weChatSendMessagePath  = "ilink/bot/sendmessage"
	weChatGetQRCodePath    = "ilink/bot/get_bot_qrcode?bot_type=3"
	weChatQRCodeStatusPath = "ilink/bot/get_qrcode_status"
)

type weChatClient struct {
	httpClient *http.Client
}

func (c *weChatClient) GetQRCode(ctx context.Context, baseURL string) (WeChatQRCode, error) {
	var response struct {
		QRCode           string `json:"qrcode"`
		QRCodeImgContent string `json:"qrcode_img_content"`
	}
	if err := c.get(ctx, baseURL, weChatGetQRCodePath, &response); err != nil {
		return WeChatQRCode{}, err
	}
	if strings.TrimSpace(response.QRCode) == "" || strings.TrimSpace(response.QRCodeImgContent) == "" {
		return WeChatQRCode{}, fmt.Errorf("微信二维码接口返回内容不完整")
	}
	return WeChatQRCode{Code: response.QRCode, Content: response.QRCodeImgContent}, nil
}

func (c *weChatClient) GetQRCodeStatus(ctx context.Context, baseURL, code string) (WeChatQRCodeStatus, error) {
	var response struct {
		Status     string `json:"status"`
		BotToken   string `json:"bot_token"`
		ILinkBotID string `json:"ilink_bot_id"`
		BaseURL    string `json:"baseurl"`
	}
	if err := c.get(ctx, baseURL, weChatQRCodeStatusPath+"?qrcode="+url.QueryEscape(code), &response); err != nil {
		return WeChatQRCodeStatus{}, err
	}
	return WeChatQRCodeStatus{Status: strings.TrimSpace(response.Status), AccountID: strings.TrimSpace(response.ILinkBotID), Token: strings.TrimSpace(response.BotToken), BaseURL: strings.TrimRight(strings.TrimSpace(response.BaseURL), "/")}, nil
}

type weChatInboundMessage struct {
	ID           string
	FromUserID   string
	ContextToken string
	Text         string
}

type weChatUpdates struct {
	SyncBuffer string
	Messages   []weChatInboundMessage
}

// weChatString accepts the two identifier encodings returned by iLink. The
// production API currently emits message_id as a JSON number, while examples
// and test fixtures use a string. Keeping the original decimal spelling also
// avoids losing precision for large message IDs.
type weChatString string

func (value *weChatString) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	switch decoded := decoded.(type) {
	case nil:
		*value = ""
		return nil
	case string:
		*value = weChatString(decoded)
		return nil
	case json.Number:
		*value = weChatString(decoded.String())
		return nil
	default:
		return fmt.Errorf("expected string or number, got %T", decoded)
	}
}

func newWeChatClient() *weChatClient {
	return &weChatClient{httpClient: &http.Client{Timeout: 45 * time.Second}}
}

func (c *weChatClient) GetUpdates(ctx context.Context, config WeChatConfig) (weChatUpdates, error) {
	var response struct {
		Ret           int    `json:"ret"`
		ErrCode       int    `json:"errcode"`
		ErrMsg        string `json:"errmsg"`
		GetUpdatesBuf string `json:"get_updates_buf"`
		Messages      []struct {
			MessageID    weChatString `json:"message_id"`
			FromUserID   string       `json:"from_user_id"`
			ContextToken string       `json:"context_token"`
			ItemList     []struct {
				Type     int `json:"type"`
				TextItem struct {
					Text string `json:"text"`
				} `json:"text_item"`
			} `json:"item_list"`
		} `json:"msgs"`
	}
	if err := c.post(ctx, config, weChatGetUpdatesPath, map[string]any{"get_updates_buf": config.SyncBuffer}, &response); err != nil {
		return weChatUpdates{}, err
	}
	if response.Ret != 0 || response.ErrCode != 0 {
		return weChatUpdates{}, fmt.Errorf("微信 getupdates 失败: ret=%d errcode=%d %s", response.Ret, response.ErrCode, response.ErrMsg)
	}
	result := weChatUpdates{SyncBuffer: response.GetUpdatesBuf}
	for _, message := range response.Messages {
		var text string
		for _, item := range message.ItemList {
			if item.Type == 1 && strings.TrimSpace(item.TextItem.Text) != "" {
				text = item.TextItem.Text
				break
			}
		}
		result.Messages = append(result.Messages, weChatInboundMessage{
			ID:           string(message.MessageID),
			FromUserID:   strings.TrimSpace(message.FromUserID),
			ContextToken: strings.TrimSpace(message.ContextToken),
			Text:         strings.TrimSpace(text),
		})
	}
	return result, nil
}

func (c *weChatClient) SendText(ctx context.Context, config WeChatConfig, toUserID, contextToken, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("微信发送文本不能为空")
	}
	message := map[string]any{
		"from_user_id":  "",
		"to_user_id":    toUserID,
		"client_id":     "wechat-client-" + randomID(),
		"message_type":  2,
		"message_state": 2,
		"item_list": []any{map[string]any{
			"type":      1,
			"text_item": map[string]string{"text": text},
		}},
	}
	if contextToken != "" {
		message["context_token"] = contextToken
	}
	var response struct {
		Ret     int    `json:"ret"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := c.post(ctx, config, weChatSendMessagePath, map[string]any{"msg": message}, &response); err != nil {
		return err
	}
	if response.Ret != 0 || response.ErrCode != 0 {
		return fmt.Errorf("微信 sendmessage 失败: ret=%d errcode=%d %s", response.Ret, response.ErrCode, response.ErrMsg)
	}
	return nil
}

func (c *weChatClient) post(ctx context.Context, config WeChatConfig, endpoint string, payload map[string]any, target any) error {
	payload["base_info"] = map[string]string{"channel_version": "2.2.0"}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultWeChatBaseURL
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("AuthorizationType", "ilink_bot_token")
	request.Header.Set("Authorization", "Bearer "+config.Token)
	request.Header.Set("Content-Length", strconv.Itoa(len(body)))
	request.Header.Set("X-WECHAT-UIN", randomUIN())
	request.Header.Set("iLink-App-Id", "bot")
	request.Header.Set("iLink-App-ClientVersion", "131584")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("微信 %s 返回 HTTP %d: %s", endpoint, response.StatusCode, strings.TrimSpace(string(raw)))
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("微信 %s 返回无效 JSON: %w", endpoint, err)
	}
	return nil
}

func (c *weChatClient) get(ctx context.Context, baseURL, endpoint string, target any) error {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultWeChatBaseURL
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/"+endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("iLink-App-Id", "bot")
	request.Header.Set("iLink-App-ClientVersion", "131584")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("微信 %s 返回 HTTP %d: %s", endpoint, response.StatusCode, strings.TrimSpace(string(raw)))
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("微信 %s 返回无效 JSON: %w", endpoint, err)
	}
	return nil
}

func randomUIN() string {
	var data [4]byte
	if _, err := rand.Read(data[:]); err != nil {
		return base64.StdEncoding.EncodeToString([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
	}
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(data[0])<<24|uint64(data[1])<<16|uint64(data[2])<<8|uint64(data[3]), 10)))
}

func randomID() string {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return base64.RawURLEncoding.EncodeToString(data[:])
}
