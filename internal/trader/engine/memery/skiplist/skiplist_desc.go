package skiplist

import (
	"github.com/shopspring/decimal"
)

// SkipListDesc 用于买盘 (Bid Book)，价格最高的排在最前面,倒序跳表，从大到小排序。
type SkipListDesc struct {
	*SkipList
}

// NewSkipListDesc 创建一个新的倒序跳表
func NewSkipListDesc() *SkipListDesc {
	return &SkipListDesc{
		SkipList: NewSkipList(),
	}
}

// Find 查找并返回第一个分数等于 score 的节点 (倒序)
func (list *SkipListDesc) Find(score decimal.Decimal) *SkipListNode {
	p := list.head
	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.GreaterThan(score) {
			p = p.Next(i)
		}
	}

	p = p.Next(0)
	if p != nil && p.score.Equal(score) {
		return p
	}
	return nil
}

// Insert 插入一个节点
func (list *SkipListDesc) Insert(score decimal.Decimal, value any) *SkipListNode {
	update := make([]*SkipListNode, list.maxLevel)
	p := list.head

	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.GreaterThan(score) {
			p = p.Next(i)
		}
		update[i] = p
	}

	level := list.randLevel()
	if level > list.level {
		for i := list.level; i < level; i++ {
			update[i] = list.head
		}
		list.level = level
	}

	newNode := NewSkipListNode(level, score, value)
	for i := 0; i < int(level); i++ {
		newNode.SetNext(i, update[i].Next(i))
		update[i].SetNext(i, newNode)
	}

	if update[0] == list.head {
		newNode.backward = nil
	} else {
		newNode.backward = update[0]
	}

	if newNode.Next(0) != nil {
		newNode.Next(0).backward = newNode
	} else {
		list.tail = newNode
	}

	list.size++
	return newNode
}

// DeleteByScore 根据分数（价格）删除一个节点 (倒序)
func (list *SkipListDesc) DeleteByScore(score decimal.Decimal) {
	update := make([]*SkipListNode, list.maxLevel)
	p := list.head
	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.GreaterThan(score) {
			p = p.Next(i)
		}
		update[i] = p
	}

	p = p.Next(0)
	if p != nil && p.score.Equal(score) {
		for i := 0; i < int(list.level) && update[i].Next(i) == p; i++ {
			update[i].SetNext(i, p.Next(i))
		}
		if p.Next(0) != nil {
			p.Next(0).backward = p.backward
		} else {
			list.tail = p.backward
		}
		for list.level > 1 && list.head.Next(int(list.level)-1) == nil {
			list.level--
		}
		list.size--
	}
}

func (list *SkipListDesc) GetIterator() *Iterator {
	return list.SkipList.GetIterator()
}
