package services

func (s *Service) AdmitUserReward(userId, rewardType string) {
	// step 1: check userId is present in useers with role client

	switch rewardType {
	case "welcome" :
		// step2 in any case check user_id and "welcome" (name) is not present in user_rewards
		// if passed, insert the record into user_rewards with status as 
		//
	}
}