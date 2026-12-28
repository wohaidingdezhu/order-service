// 第一个练习只需要 Go，无需启动数据库。
package main

import "fmt"

func main() {
	stock := 10   // 货架上原有 10 件
	quantity := 2 // 想买几件？分别改成 3、11，再运行

	if quantity > 0 && quantity <= stock {
		stock -= quantity // 等价于 stock = stock - quantity
	} else {
		fmt.Println("购买数量无效或库存不足")
	}
	fmt.Printf("剩余 %d 件\n", stock)
}
