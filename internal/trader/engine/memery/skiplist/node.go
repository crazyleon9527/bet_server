package skiplist

import (
	"github.com/shopspring/decimal"
)

// SkipListLevel 定义了跳表节点的每一层结构
type SkipListLevel struct {
	forward *SkipListNode
	span    uint64
}

// SkipListNode 是跳表中的基本节点单元
type SkipListNode struct {
	backward *SkipListNode
	level    []SkipListLevel
	value    any
	score    decimal.Decimal
}

// NewSkipListNode 创建一个新的跳表节点
// 将 value 类型从 INodeValue 改为 any
func NewSkipListNode(level uint64, score decimal.Decimal, value any) *SkipListNode {
	return &SkipListNode{
		backward: nil,
		level:    make([]SkipListLevel, level),
		value:    value,
		score:    score,
	}
}

// Next 返回第i层的下一个节点
func (node *SkipListNode) Next(i int) *SkipListNode {
	return node.level[i].forward
}

// SetNext 设置第i层的下一个节点
func (node *SkipListNode) SetNext(i int, next *SkipListNode) {
	node.level[i].forward = next
}

// Pre 返回上一个节点（在最底层）
func (node *SkipListNode) Pre() *SkipListNode {
	return node.backward
}

// Value 获取节点存储的值
// 返回值类型改为 any
func (node *SkipListNode) Value() any {
	return node.value
}

// Score 获取节点的分数（价格）
func (node *SkipListNode) Score() decimal.Decimal {
	return node.score
}
