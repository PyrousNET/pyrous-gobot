package users

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

const KeyPrefix = "user-"

type (
	User struct {
		Id        string `json:"id"`
		Name      string `json:"name"`
		Message   string `json:"message"`
		SyndFeed  string `json:"synd-feed"`
		FeedCount int    `json:"feed-count"`
	}
)

func SetupUsers(adapter platform.Adapter, c cache.Cache) error {
	chatUsers, err := adapter.ListUsers(context.Background())
	if err != nil {
		return err
	}
	for _, user := range chatUsers {
		newUser := User{Id: user.ID, Name: user.Username}
		encoded, _ := json.Marshal(newUser)
		c.Put(KeyPrefix+user.Username, encoded)
	}
	return nil
}

func HandleMessage(message platform.Message, c cache.Cache) error {
	username := message.User.Username
	if username == "" {
		return nil
	}
	key := KeyPrefix + username
	persisted, ok, _ := GetUser(username, c)

	if ok {
		persisted.Message = message.Text

		ub, _ := json.Marshal(persisted)
		c.Put(key, ub)
	}

	return nil
}

func GetUser(username string, c cache.Cache) (User, bool, error) {
	key := KeyPrefix + username

	u, ok, err := c.Get(key)
	if err != nil {
		return User{}, false, fmt.Errorf("error communicating with redis: %v", err)
	}

	if ok {
		usr, err := getUserFromUnknownType(u, err)
		if err != nil {
			return User{}, false, fmt.Errorf("error unmarshalling user: %v", err)
		}

		return usr, ok, nil
	}

	return User{}, ok, nil
}

func GetUsers(c cache.Cache) ([]User, bool, error) {
	userKeys, kerr := c.GetKeys(KeyPrefix)
	if kerr != nil {
		return []User{}, false, kerr
	}
	var users []User
	var err error

	for _, key := range userKeys {
		u, ok, e := c.Get(key)
		err = e

		if ok {
			var user User
			user, err = getUserFromUnknownType(u, err)
			users = append(users, user)
		} else {
			break
		}
	}

	return users, true, err
}

func getUserFromUnknownType(u interface{}, err error) (User, error) {
	var user User

	if reflect.TypeOf(u).String() != "[]uint8" {
		err := json.Unmarshal([]byte(u.(string)), &user)
		return user, err
	}

	err = json.Unmarshal(u.([]byte), &user)

	return user, err
}

func UpdateUser(user User, c cache.Cache) (User, bool) {
	key := KeyPrefix + user.Name

	c.Put(key, user)

	return user, true
}
