"""A free pre-call hook that refuses the request field which makes a call cost nothing (see Q9)."""
from fastapi import HTTPException

from litellm.integrations.custom_logger import CustomLogger


class Refuse(CustomLogger):
    async def async_pre_call_hook(self, user_api_key_dict, cache, data, call_type):
        if "custom_llm_provider" in data:
            raise HTTPException(status_code=400, detail="custom_llm_provider is not allowed in the request")
        return data


refuse = Refuse()
