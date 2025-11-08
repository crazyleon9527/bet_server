package request

// PageReq 定义了所有分页请求都应包含的基础参数
type PageReq struct {
	Page     uint64 `form:"page" binding:"omitempty,gte=1"`
	PageSize uint64 `form:"pageSize" binding:"omitempty,gte=1,lte=100"`
}

// 定义分页的默认值和最大值
const (
	DefaultPage     = 1
	DefaultPageSize = 10
	MaxPageSize     = 100
)

// Normalize 方法为分页参数设置默认值和上限
// 任何嵌入了 PageReq 的结构体都可以调用此方法
func (p *PageReq) Normalize() {
	if p.Page <= 0 {
		p.Page = DefaultPage
	}
	if p.PageSize <= 0 {
		p.PageSize = DefaultPageSize
	}
	if p.PageSize > MaxPageSize {
		p.PageSize = MaxPageSize
	}
}
