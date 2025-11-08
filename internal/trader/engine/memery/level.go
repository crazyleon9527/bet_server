package memery

import (
	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/shopspring/decimal"
)

// orderNode 是价格队列双向链表中的节点
type orderNode struct {
	order *core.Order
	prev  *orderNode
	next  *orderNode
}

// priceLevel 代表订单簿中的一个价格水平，对应跳表中的一个节点
type priceLevel struct {
	price decimal.Decimal // 该价格水平的价格
	total decimal.Decimal // 该价格水平的总订单量

	// 订单队列（双向链表）
	head   *orderNode
	tail   *orderNode
	length int
}

// newPriceLevel 创建一个新的价格水平对象
func newPriceLevel(price decimal.Decimal) *priceLevel {
	return &priceLevel{
		price:  price,
		total:  decimal.Zero,
		head:   nil,
		tail:   nil,
		length: 0,
	}
}

// addOrder 向价格水平的队尾添加一个订单
func (pl *priceLevel) addOrder(order *core.Order) *orderNode {
	node := &orderNode{order: order}

	if pl.length == 0 {
		pl.head = node
		pl.tail = node
	} else {
		node.prev = pl.tail
		pl.tail.next = node
		pl.tail = node
	}

	pl.length++
	pl.total = pl.total.Add(order.Amount)
	return node
}

// removeOrder 从价格水平的链表中移除一个订单节点
func (pl *priceLevel) removeOrder(node *orderNode) {
	if node.prev != nil {
		node.prev.next = node.next
	} else { // 头节点
		pl.head = node.next
	}

	if node.next != nil {
		node.next.prev = node.prev
	} else { // 尾节点
		pl.tail = node.prev
	}

	// 清理指针，帮助GC
	node.prev = nil
	node.next = nil

	pl.length--
	pl.total = pl.total.Sub(node.order.Amount)
}
