package adapter

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
)

func readRequestBodyBounded(c *gin.Context) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxJSONRequestBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxJSONRequestBodyBytes {
		return nil, fmt.Errorf("request body exceeds maximum allowed size (%d bytes)", maxJSONRequestBodyBytes)
	}
	return body, nil
}

func decodeRequest(c *gin.Context, target interface{}) error {
	body, err := readRequestBodyBounded(c)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

// decodeGeminiRequest 读取 Gemini 原生请求，字段名按 proto3 JSON 规则接受下划线与驼峰两种写法
func decodeGeminiRequest(c *gin.Context, target interface{}) error {
	body, err := readRequestBodyBounded(c)
	if err != nil {
		return err
	}
	if body, err = geminiCamelKeys(body); err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

func setUnsupportedParameters(c *gin.Context, parameters []string) {
	if len(parameters) == 0 {
		return
	}
	c.Header("X-Gemini-Web2API-Unsupported-Parameters", strings.Join(parameters, ","))
}
