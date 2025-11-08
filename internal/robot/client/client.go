package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/hashrace/bet-server/pkg/crypto"
	"io"
	"net/http"
	"time"
)

// Client API 客户端，同时管理 S2S 凭证和 C2S 的 JWT
type Client struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	apiSecret  string
	jwtToken   string // 用于 C2S 请求
}

func NewClient(baseURL, apiKey, apiSecret string) (*Client, error) {
	if len(apiSecret) != 32 {
		return nil, fmt.Errorf("apiSecret 长度必须为32字节, 当前为 %d", len(apiSecret))
	}
	return &Client{
		httpClient: &http.Client{Timeout: 10 * time.Second},
		baseURL:    baseURL,
		apiKey:     apiKey,
		apiSecret:  apiSecret,
	}, nil
}

// Authenticate 【新增】通过 S2S 认证接口获取并存储 JWT
func (c *Client) Authenticate(ctx context.Context, uid uint64, username string) error {
	reqData := PartnerAuthDataRequest{
		Uid:      uid,
		Username: username,
	}
	var respData PartnerAuthDataResponse

	// 调用 S2S 请求核心
	err := c.doS2SRequest(ctx, "/api/partner/auth", &reqData, &respData)
	if err != nil {
		return fmt.Errorf("S2S认证失败: %w", err)
	}
	if respData.Token == "" {
		return fmt.Errorf("S2S认证成功，但未返回token")
	}
	c.jwtToken = respData.Token
	return nil
}

// CreateOrder 使用 S2S 加密通道创建订单
func (c *Client) CreateOrder(ctx context.Context, orderReq PartnerCreateOrderDataRequest) (*PartnerCreateOrderDataResponse, error) {
	var respData PartnerCreateOrderDataResponse
	err := c.doS2SRequest(ctx, "/api/partner/order/create", &orderReq, &respData)
	if err != nil {
		return nil, err
	}
	return &respData, nil
}

// CancelOrder 使用 S2S 加密通道取消订单
func (c *Client) CancelOrder(ctx context.Context, cancelReq PartnerCancelOrderDataRequest) (*PartnerCancelOrderDataResponse, error) {
	var respData PartnerCancelOrderDataResponse
	err := c.doS2SRequest(ctx, "/api/partner/order/cancel", &cancelReq, &respData)
	if err != nil {
		return nil, err
	}
	return &respData, nil
}

// listTopicsByPage 获取议题列表
func (c *Client) listTopicsByPage(ctx context.Context, page, pageSize int) (*PageResult, error) {
	reqData := C2STopicListRequest{}
	reqData.Page = uint64(page)
	reqData.PageSize = uint64(pageSize)

	var pageResult PageResult
	// 调用 C2S 请求核心
	err := c.doJWTRequest(ctx, "POST", "/api/topic/list", reqData, &pageResult)
	if err != nil {
		return nil, err
	}
	return &pageResult, nil
}

// ListAllOpenTopics 【新增】一个处理分页的函数，供机器人调用
// 它会循环获取所有页面的话题数据
func (c *Client) ListAllOpenTopics(ctx context.Context) ([]*Topic, error) {
	allTopics := make([]*Topic, 0)
	var page = 1
	const pageSize = 100 // 每次获取100条

	for {
		pageResult, err := c.listTopicsByPage(ctx, page, pageSize)
		if err != nil {
			return nil, fmt.Errorf("获取第 %d 页话题失败: %w", page, err)
		}

		var topicsOnPage []*Topic
		if err := json.Unmarshal(pageResult.List, &topicsOnPage); err != nil {
			return nil, fmt.Errorf("解析第 %d 页话题失败: %w", page, err)
		}

		if len(topicsOnPage) == 0 {
			break // 没有更多数据了
		}

		allTopics = append(allTopics, topicsOnPage...)

		// 检查是否已达到总数
		if int64(len(allTopics)) >= pageResult.Total {
			break // 已获取所有话题
		}

		page++ // 准备获取下一页
	}
	return allTopics, nil
}

// GetTopicByID 使用 C2S 公开通道 (携带JWT) 获取单个话题详情
func (c *Client) GetTopicByID(ctx context.Context, topicID uint64) (*Topic, error) {
	reqData := struct {
		TopicID uint64 `json:"topicId"`
	}{
		TopicID: topicID,
	}
	var topic Topic
	// 调用 C2S 请求核心
	err := c.doJWTRequest(ctx, "POST", "/api/topic/view", reqData, &topic)
	if err != nil {
		return nil, err
	}
	return &topic, nil
}

// ListRecentTrades 使用 C2S (携带JWT) 获取某个期权的最近成交记录
func (c *Client) ListRecentTrades(ctx context.Context, optionID uint64, limit int) ([]*Trade, error) {
	reqData := C2STopicTradesRequest{
		OptionID: optionID,
		Limit:    limit,
	}

	var trades []*Trade
	err := c.doJWTRequest(ctx, "POST", "/api/topic/trades", reqData, &trades)
	if err != nil {
		return nil, fmt.Errorf("获取期权 %d 的历史成交失败: %w", optionID, err)
	}
	return trades, nil
}

// doS2SRequest 处理 S2S 加密请求
func (c *Client) doS2SRequest(ctx context.Context, path string, reqData interface{}, respData interface{}) error {
	// 动态注入 timestamp 和 nonce
	switch r := reqData.(type) {
	case *PartnerAuthDataRequest:
		r.Timestamp = time.Now().Unix()
		r.Nonce = uuid.New().String()
	case *PartnerCreateOrderDataRequest:
		r.Timestamp = time.Now().Unix()
		r.Nonce = uuid.New().String()
	case *PartnerCancelOrderDataRequest:
		r.Timestamp = time.Now().Unix()
		r.Nonce = uuid.New().String()
	}

	plaintext, err := json.Marshal(reqData)
	if err != nil {
		return err
	}
	encryptedData, err := crypto.EncryptWithAESGCM(plaintext, c.apiSecret)
	if err != nil {
		return err
	}

	s2sReq := S2SRequest{ApiKey: c.apiKey, Data: encryptedData}
	reqBody, _ := json.Marshal(s2sReq)

	// 发送请求并获取加密响应
	encryptedRespData, err := c.doPublicRequest(ctx, "POST", path, bytes.NewReader(reqBody), nil)
	if err != nil {
		return err
	}

	// 解密响应
	decryptedData, err := crypto.DecryptWithAESGCM(string(encryptedRespData), c.apiSecret)
	if err != nil {
		return fmt.Errorf("解密响应荷载失败: %w", err)
	}

	// 解析到目标结构体
	return json.Unmarshal(decryptedData, respData)
}

// doJWTRequest 处理 C2S 公开请求 (携带JWT)
func (c *Client) doJWTRequest(ctx context.Context, method, path string, reqData interface{}, respData interface{}) error {
	var reqBody io.Reader
	if reqData != nil {
		jsonBody, err := json.Marshal(reqData)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(jsonBody)
	}

	// 构造请求，并带上JWT
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+c.jwtToken)

	rawRespData, err := c.doPublicRequest(ctx, method, path, reqBody, headers)
	if err != nil {
		return err
	}

	// 直接解析到目标结构体
	return json.Unmarshal(rawRespData, respData)
}

// doPublicRequest 是最底层的HTTP请求函数
func (c *Client) doPublicRequest(ctx context.Context, method, path string, body io.Reader, headers http.Header) (json.RawMessage, error) {
	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if headers != nil {
		for key, values := range headers {
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("执行请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应体失败: %w", err)
	}

	var genericResp struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(respBodyBytes, &genericResp); err != nil {
		return nil, fmt.Errorf("解析外层响应失败: %s", string(respBodyBytes))
	}

	// bet-server 返回的 code 为 200 或 0 都代表成功
	if genericResp.Code != 200 && genericResp.Code != 0 {
		return nil, fmt.Errorf("API业务错误: code=%d, message=%s", genericResp.Code, genericResp.Message)
	}

	// 对于S2S接口，Data字段是加密后的字符串，需要进一步解析
	var encryptedDataStr string
	if err := json.Unmarshal(genericResp.Data, &encryptedDataStr); err == nil {
		// 如果能成功解析为字符串，说明是S2S响应，直接返回
		return []byte(encryptedDataStr), nil
	}

	// 如果不能解析为字符串，说明是C2S响应，Data字段是JSON对象，直接返回
	return genericResp.Data, nil
}
