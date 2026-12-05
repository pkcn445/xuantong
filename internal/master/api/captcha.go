package api

import (
	"encoding/base64"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/captcha"
)

// LoginCaptcha 签发一张登录用图片验证码（公开接口，登录页未认证时调用）。
//
// 签发无需鉴权，因此必须自带抗滥用手段：
//   - 按来源地址令牌桶限流（pkg/captcha 内部的 httplimit.RateLimiter）；
//   - 全局未消费验证码数量上限；
//   - 响应声明不可缓存（图片与答案都只该被这一次登录流程使用）。
func (h *Handler) LoginCaptcha(c *gin.Context) {
	store, _ := h.captchas()
	id, code, ok := store.Issue(c.ClientIP())
	if !ok {
		c.Header("Cache-Control", "no-store")
		failJSON(c, 429, "验证码获取过于频繁，请稍后再试！")
		return
	}
	img, err := captcha.RenderPNG(code, captcha.DefaultWidth, captcha.DefaultHeight)
	if err != nil {
		h.log(c.FullPath(), "生成图片验证码失败："+err.Error())
		failJSON(c, 500, "生成图片验证码失败！")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.JSON(200, gin.H{"code": 200, "data": gin.H{
		"captcha_id": id,
		"image":      "data:image/png;base64," + base64.StdEncoding.EncodeToString(img),
		"expires_in": int(captcha.TTL / time.Second),
	}})
}
