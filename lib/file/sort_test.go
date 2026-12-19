package file

import "testing"

func TestSortClientsNowConn(t *testing.T) {
	list := []*Client{
		{Id: 1, NowConn: 30},
		{Id: 2, NowConn: 5},
		{Id: 3, NowConn: 120},
	}
	SortClients(list, "NowConn", "asc")
	if list[0].Id != 2 || list[1].Id != 1 || list[2].Id != 3 {
		t.Fatalf("ascending order wrong: %d,%d,%d", list[0].Id, list[1].Id, list[2].Id)
	}
	SortClients(list, "NowConn", "desc")
	if list[0].Id != 3 || list[1].Id != 1 || list[2].Id != 2 {
		t.Fatalf("descending order wrong: %d,%d,%d", list[0].Id, list[1].Id, list[2].Id)
	}
}
