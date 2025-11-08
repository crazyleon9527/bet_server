package skiplist

import (
	"github.com/shopspring/decimal"
	"math/rand"
	"time"
)

const (
	defaultMaxLevel = 32
	defaultP        = 0.25
)

// SkipList 正序跳表，从小到大排序。
type SkipList struct {
	head     *SkipListNode
	tail     *SkipListNode
	size     uint64
	level    uint64
	maxLevel uint64
	p        float32
}

// NewSkipList 创建一个新的正序跳表
func NewSkipList() *SkipList {
	return &SkipList{
		head:     NewSkipListNode(defaultMaxLevel, decimal.Zero, nil),
		size:     0,
		level:    1,
		maxLevel: defaultMaxLevel,
		p:        defaultP, // 使用固定概率以保证行为一致性，可按需保留随机
	}
}

// Insert 插入一个节点
func (list *SkipList) Insert(score decimal.Decimal, value any) *SkipListNode {
	update := make([]*SkipListNode, list.maxLevel)
	p := list.head

	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.LessThan(score) {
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

// First 返回第一个有效节点 (价格最低的)
func (list *SkipList) First() *SkipListNode {
	return list.head.Next(0)
}

// randLevel 生成一个随机的层级
func (list *SkipList) randLevel() uint64 {
	var level uint64 = 1
	// 使用 time.Now() 作为种子源，避免每次运行产生相同的随机序列
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	for r.Float32() < list.p && level < list.maxLevel {
		level++
	}
	return level
}

// Iterator 用于遍历跳表
type Iterator struct {
	node *SkipListNode
}

func (list *SkipList) GetIterator() *Iterator {
	return &Iterator{node: list.head}
}

func (it *Iterator) HasNext() bool {
	return it.node.Next(0) != nil
}

func (it *Iterator) Next() *SkipListNode {
	it.node = it.node.Next(0)
	return it.node
}

// Find 查找并返回第一个分数等于 score 的节点，如果不存在则返回 nil
func (list *SkipList) Find(score decimal.Decimal) *SkipListNode {
	p := list.head
	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.LessThan(score) {
			p = p.Next(i)
		}
	}

	p = p.Next(0)
	if p != nil && p.score.Equal(score) {
		return p
	}
	return nil
}

// DeleteByScore 根据分数（价格）删除一个节点
func (list *SkipList) DeleteByScore(score decimal.Decimal) {
	update := make([]*SkipListNode, list.maxLevel)
	p := list.head
	for i := int(list.level) - 1; i >= 0; i-- {
		for p.Next(i) != nil && p.Next(i).score.LessThan(score) {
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
