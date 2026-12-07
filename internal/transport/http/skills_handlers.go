package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/skills"
)

type createSkillRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

func listSkills() gin.HandlerFunc {
	return func(c *gin.Context) {
		catalog, err := skills.NewUserCatalog()
		if err != nil {
			c.String(http.StatusInternalServerError, "无法定位当前用户的 Skill 目录: %s", err)
			return
		}
		items, err := catalog.List()
		if err != nil {
			c.String(http.StatusInternalServerError, "读取 Skill 列表失败: %s", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	}
}

func readSkill() gin.HandlerFunc {
	return func(c *gin.Context) {
		catalog, err := skills.NewUserCatalog()
		if err != nil {
			c.String(http.StatusInternalServerError, "无法定位当前用户的 Skill 目录: %s", err)
			return
		}
		item, err := catalog.Read(c.Param("name"))
		if err != nil {
			if err == skills.ErrNotFound {
				c.String(http.StatusNotFound, "Skill 不存在: %s", c.Param("name"))
				return
			}
			c.String(http.StatusInternalServerError, "读取 Skill 内容失败: %s", err)
			return
		}
		c.JSON(http.StatusOK, item)
	}
}

func createSkill() gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createSkillRequest
		if !decodeJSON(c, &body) {
			return
		}
		catalog, err := skills.NewUserCatalog()
		if err != nil {
			c.String(http.StatusInternalServerError, "无法定位当前用户的 Skill 目录: %s", err)
			return
		}
		item, err := catalog.Create(body.Name, body.Description, body.Content)
		if err != nil {
			if err == skills.ErrAlreadyExists {
				c.String(http.StatusConflict, "Skill 已存在: %s", body.Name)
				return
			}
			c.String(http.StatusBadRequest, "创建 Skill 失败: %s", err)
			return
		}
		c.JSON(http.StatusCreated, item)
	}
}
