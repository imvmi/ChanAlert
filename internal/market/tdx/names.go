package tdx

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Security 是证券列表里的一项。
type Security struct {
	Code string
	Name string
}

const securityListCommand = 0x0450

// SecurityList 取某市场（0 深圳、1 上海）从 start 开始的一页证券（每页约 1000 只）。
func (c *Client) SecurityList(ctx context.Context, market uint16, start int) ([]Security, error) {
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint16(payload, market)
	binary.LittleEndian.PutUint16(payload[2:], uint16(start))
	body, err := c.call(ctx, securityListCommand, 1, payload)
	if err != nil {
		return nil, err
	}
	if len(body) < 2 {
		return nil, fmt.Errorf("证券列表响应过短")
	}
	n := int(binary.LittleEndian.Uint16(body))
	if len(body) < 2+n*29 {
		return nil, fmt.Errorf("证券列表响应长度 %d 不足 %d 条", len(body), n)
	}
	dec := simplifiedchinese.GBK.NewDecoder()
	out := make([]Security, 0, n)
	for i := 0; i < n; i++ {
		e := body[2+i*29 : 2+(i+1)*29]
		raw := bytes.TrimRight(e[8:16], "\x00 ")
		name, err := dec.Bytes(raw)
		if err != nil {
			name = raw
		}
		out = append(out, Security{Code: string(e[:6]), Name: strings.TrimSpace(string(name))})
	}
	return out, nil
}

// 期货品种中文名（主连显示为“豆粕主连”，合约显示为“豆粕2705”）。
var futuresNames = map[string]string{
	"A": "豆一", "B": "豆二", "M": "豆粕", "Y": "豆油", "P": "棕榈油", "C": "玉米", "CS": "玉米淀粉", "JD": "鸡蛋", "L": "塑料", "V": "PVC",
	"PP": "聚丙烯", "J": "焦炭", "JM": "焦煤", "I": "铁矿石", "EG": "乙二醇", "EB": "苯乙烯", "PG": "液化气", "RR": "粳米", "LH": "生猪", "LG": "原木", "BZ": "纯苯",
	"CU": "沪铜", "AL": "沪铝", "ZN": "沪锌", "PB": "沪铅", "NI": "沪镍", "SN": "沪锡", "AU": "沪金", "AG": "沪银", "RB": "螺纹钢", "WR": "线材",
	"HC": "热卷", "FU": "燃油", "BU": "沥青", "RU": "橡胶", "SP": "纸浆", "SS": "不锈钢", "AO": "氧化铝", "BR": "合成橡胶", "AD": "铸造铝", "OP": "胶版纸",
	"SR": "白糖", "CF": "棉花", "TA": "PTA", "MA": "甲醇", "FG": "玻璃", "RM": "菜粕", "OI": "菜油", "ZC": "动力煤", "SF": "硅铁", "SM": "锰硅",
	"AP": "苹果", "CJ": "红枣", "UR": "尿素", "SA": "纯碱", "PF": "短纤", "PK": "花生", "CY": "棉纱", "PX": "对二甲苯", "SH": "烧碱", "PR": "瓶片",
	"IF": "沪深300股指", "IH": "上证50股指", "IC": "中证500股指", "IM": "中证1000股指", "T": "十年国债", "TF": "五年国债", "TS": "二年国债", "TL": "三十年国债",
	"SI": "工业硅", "LC": "碳酸锂", "PS": "多晶硅",
}

// FuturesName 返回期货合约的中文名，如 M2705 → 豆粕2705、ML8 → 豆粕主连；不认识时返回空。
func FuturesName(symbol string) string {
	m := futuresRe.FindStringSubmatch(symbol)
	if m == nil || futuresNames[m[1]] == "" {
		return ""
	}
	switch m[2] {
	case "L8":
		return futuresNames[m[1]] + "主连"
	case "L9":
		return futuresNames[m[1]] + "指数"
	}
	return futuresNames[m[1]] + m[2]
}
